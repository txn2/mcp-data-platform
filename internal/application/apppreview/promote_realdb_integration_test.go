//go:build integration

package apppreview_test

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appmove"
	"github.com/txn2/mcp-data-platform/internal/application/apppreview"
	"github.com/txn2/mcp-data-platform/internal/application/apprunrole"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/platform/migrationstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

const (
	conn    = "orders"
	devSch  = "shop"
	prodSch = "shop_prod"
)

// ledgerKit applies migrations to schemas of a real database, each in a
// transaction with its row in a ledger, as the connection kind does. The kind
// itself takes no server older than PostgreSQL 17, and this test also runs on
// the platform's own, which may be older.
type ledgerKit struct{ db *sql.DB }

func (k ledgerKit) Status(ctx context.Context, _, schema string, ms []postgres.Migration) (*postgres.LedgerStatus, error) {
	if _, err := k.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS public.test_ledger (schema_name text, version int, PRIMARY KEY (schema_name, version))`); err != nil {
		return nil, err
	}
	st := &postgres.LedgerStatus{}
	for _, m := range ms {
		var done bool
		if err := k.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM public.test_ledger WHERE schema_name = $1 AND version = $2)`, schema, m.Version).Scan(&done); err != nil {
			return nil, err
		}
		if done {
			st.Applied = append(st.Applied, postgres.Applied{Version: m.Version, Name: m.Name})
		} else {
			st.Pending = append(st.Pending, m)
		}
	}
	return st, nil
}

func (k ledgerKit) in(ctx context.Context, schema string, fn func(tx *sql.Tx) error) error {
	tx, err := k.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS `+schema); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `SET LOCAL search_path = `+schema); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (ledgerKit) PlanMigrations(context.Context, string, string, []postgres.Migration) (*postgres.Plan, error) {
	return &postgres.Plan{}, nil
}

func (ledgerKit) PlanConfined(context.Context, string, string, []postgres.Migration) (*postgres.Plan, error) {
	return &postgres.Plan{}, nil
}

func (k ledgerKit) Apply(ctx context.Context, o postgres.ApplyOptions, ms []postgres.Migration) ([]postgres.Migration, error) {
	st, err := k.Status(ctx, o.Connection, o.Schema, ms)
	if err != nil {
		return nil, err
	}
	var done []postgres.Migration
	for _, m := range st.Pending {
		if err := appmove.StillHeld(ctx); err != nil {
			return done, err
		}
		err := k.in(ctx, o.Schema, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, m.Up); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO public.test_ledger VALUES ($1, $2)`, o.Schema, m.Version)
			return err
		})
		if err != nil {
			return done, err
		}
		done = append(done, m)
	}
	return done, nil
}

func (k ledgerKit) Revert(ctx context.Context, o postgres.ApplyOptions, ms []postgres.Migration, to int) ([]postgres.Migration, error) {
	var done []postgres.Migration
	for _, m := range slices.Backward(ms) {
		if m.Version <= to {
			continue
		}
		if err := appmove.StillHeld(ctx); err != nil {
			return done, err
		}
		err := k.in(ctx, o.Schema, func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, `DELETE FROM public.test_ledger WHERE schema_name = $1 AND version = $2`, o.Schema, m.Version)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return nil
			}
			if o.Only != nil && !slices.Contains(o.Only, m.Version) {
				return fmt.Errorf("migration %d was not decided on", m.Version)
			}
			done = append(done, m)
			_, err = tx.ExecContext(ctx, m.Down)
			return err
		})
		if err != nil {
			return done, err
		}
	}
	return done, nil
}

// promotion is an application with dev and prod, each in a schema of its own.
type promotion struct {
	t      *testing.T
	svc    *appsvc.Service
	store  *migrationstore.Store
	schema *appschema.Schema
	apps   *appstore.Store
	// data is the database the application's schemas are in.
	data *sql.DB
}

func (p *promotion) exists(relation string) (there bool) {
	p.t.Helper()
	require.NoError(p.t, p.data.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, relation).Scan(&there))
	return there
}

func newPromotion(t *testing.T, platform, data *sql.DB, kit appschema.Kit) *promotion {
	t.Helper()
	ctx := context.Background()
	p := &promotion{t: t, store: migrationstore.New(platform), apps: appstore.New(platform), data: data}
	p.schema = &appschema.Schema{Kit: func() appschema.Kit { return kit }, Store: p.store}
	p.svc = p.replica(platform)
	a := &application.Application{
		ID: appstore.NewID(), Name: "shop", OwnerEmail: "dana@example.com", CreatedBy: "dana@example.com",
		Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}},
	}
	require.NoError(t, p.apps.Create(ctx, a))
	require.NoError(t, p.apps.SetSchema(ctx, a.ID, application.HeldSchema{Connection: conn, Schema: devSch, AddedBy: "admin@example.com"}))
	require.NoError(t, p.apps.SetEnvironmentSchema(ctx, a.ID, "prod", application.HeldSchema{Connection: conn, Schema: prodSch, AddedBy: "admin@example.com"}, "admin@example.com"))
	return p
}

// replica is the service of a process of its own over the same database.
func (p *promotion) replica(platform *sql.DB) *appsvc.Service {
	return &appsvc.Service{Store: p.apps, Environments: p.apps, Schema: p.schema, Moves: appmove.On(advisorylock.New(platform))}
}

func (p *promotion) migration(version int, up, down string) {
	p.t.Helper()
	_, err := p.store.Put(context.Background(), postgres.Migration{
		Connection: conn, Schema: devSch, Version: version, Name: "m", Up: up, Down: down,
		Transactional: true, Checksum: postgres.ChecksumOf(up, down, true),
	})
	require.NoError(p.t, err)
}

func (p *promotion) preview() []int {
	p.t.Helper()
	a, err := p.svc.Find(context.Background(), "shop")
	require.NoError(p.t, err)
	m, err := apppreview.Promote(context.Background(), apppreview.Deps{
		Release: p.apps.Release, Schema: p.schema,
		Names: func(context.Context, []string) (map[string]string, error) { return map[string]string{}, nil },
		Next:  func(context.Context, string) (int, error) { return 0, nil },
	}, a, "dev", 0)
	require.NoError(p.t, err)
	assert.Equal(p.t, prodSch, m.Migrations.Schema)
	out := []int{}
	for _, n := range m.Migrations.Apply {
		out = append(out, n.Version)
	}
	return out
}

func (p *promotion) prodRuns() int {
	p.t.Helper()
	a, err := p.svc.Find(context.Background(), "shop")
	require.NoError(p.t, err)
	return a.Environments[1].Release
}

var theAdmin = application.Actor{Email: "admin@example.com", Admin: true}

// promotes holds a promotion to its preview: the migrations the preview lists
// are applied to the schema of the environment promoted to, before it moves,
// and one that fails there leaves the environment at the release it ran.
func (p *promotion) promotes() {
	t, ctx := p.t, context.Background()
	p.migration(1, "CREATE TABLE products (id bigint PRIMARY KEY)", "DROP TABLE products")
	first, err := p.svc.Release(ctx, theAdmin, "shop", "")
	require.NoError(t, err)
	assert.True(t, p.exists(devSch+".products"), "a release applies to the first environment")
	assert.False(t, p.exists(prodSch+".products"), "and to no other")

	assert.Equal(t, []int{1}, p.preview())
	assert.False(t, p.exists(prodSch+".products"), "a preview changes nothing")
	done, err := p.svc.Promote(ctx, theAdmin, "shop", "dev", 0)
	require.NoError(t, err)
	assert.Equal(t, []int{1}, done.Applied, "the promotion applies what the preview listed")
	assert.True(t, p.exists(prodSch+".products"))
	assert.Equal(t, first.Number, p.prodRuns())

	// Prod holds what dev does not, so the next migration fails only there.
	p.migration(2, "CREATE TABLE carts (id bigint PRIMARY KEY)", "DROP TABLE carts")
	p.migration(3, "CREATE UNIQUE INDEX one_product ON products ((1))", "DROP INDEX one_product")
	_, err = p.svc.Release(ctx, theAdmin, "shop", "")
	require.NoError(t, err)
	_, err = p.data.Exec("INSERT INTO " + prodSch + ".products VALUES (1), (2)")
	require.NoError(t, err)
	assert.Equal(t, []int{2, 3}, p.preview())
	_, err = p.svc.Promote(ctx, theAdmin, "shop", "dev", 0)
	require.ErrorContains(t, err, "nothing was promoted")
	assert.Equal(t, first.Number, p.prodRuns(), "a failed migration leaves the environment where it was")
	assert.False(t, p.exists(prodSch+".carts"), "and takes back the ones before it")
	assert.True(t, p.exists(devSch+".carts"))
}

func TestPromote_AppliesWhatThePreviewLists_RealDB(t *testing.T) {
	db := testdb.New(t)
	newPromotion(t, db, db, ledgerKit{db: db}).promotes()
}

// The same through the connection kind itself, on the servers it takes.
func TestPromote_AppliesThroughTheToolkit_RealDB(t *testing.T) {
	testdb.OnAppDBTargets(t, func(t *testing.T) {
		platform, data, tk := throughTheToolkit(t)
		newPromotion(t, platform, data, tk).promotes()
	})
}

// throughTheToolkit is a target's platform database, the database its
// connection is on, and the toolkit wired as the platform wires it.
func throughTheToolkit(t *testing.T) (platform, data *sql.DB, tk *postgres.Toolkit) {
	t.Helper()
	db := testdb.AppDBTarget(t)
	multi, err := postgres.ParseMultiConfig(conn, map[string]map[string]any{conn: db.Target})
	require.NoError(t, err)
	tk = postgres.NewMulti(multi)
	tk.SetConnectGuard(postgres.OwnDatabaseGuard(db.Platform))
	tk.SetMigrationStore(migrationstore.New(db.Platform))
	tk.SetMoves(apprunrole.Moves(db.Platform))
	t.Cleanup(func() { _ = tk.Close() })
	data, err = sql.Open("postgres", fmt.Sprintf("host=%v port=%v dbname=%v user=%v password=%v sslmode=disable",
		db.Target["host"], db.Target["port"], db.Target["database"], db.Target["user"], db.Target["password"]))
	require.NoError(t, err)
	t.Cleanup(func() { _ = data.Close() })
	return db.Platform, data, tk
}
