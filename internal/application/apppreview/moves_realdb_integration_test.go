//go:build integration

package apppreview_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// Two people, or a person and an agent, on two replicas, moving one
// application (#3584). Each test runs on the platform's own PostgreSQL and,
// through the connection kind, on the servers that takes.
func onEach(t *testing.T, test func(t *testing.T, platform, data *sql.DB, kit appschema.Kit)) {
	t.Helper()
	t.Run("platform", func(t *testing.T) {
		db := testdb.New(t)
		test(t, db, db, ledgerKit{db: db})
	})
	testdb.OnAppDBTargets(t, func(t *testing.T) {
		platform, data, tk := throughTheToolkit(t)
		test(t, platform, data, tk)
	})
}

// gateKey is the lock a migration of these tests waits for, so a test decides
// how long it runs.
const gateKey = 991

// gate holds the lock; opened gives it back. waiting returns once a migration
// waits for it.
type gate struct {
	t    *testing.T
	data *sql.DB
	hold *sql.Conn
}

func closeGate(t *testing.T, data *sql.DB) *gate {
	t.Helper()
	hold, err := data.Conn(context.Background())
	require.NoError(t, err)
	_, err = hold.ExecContext(context.Background(), `SELECT pg_advisory_lock($1)`, gateKey)
	require.NoError(t, err)
	t.Cleanup(func() { _ = hold.Close() })
	return &gate{t: t, data: data, hold: hold}
}

func (g *gate) waiting() {
	g.t.Helper()
	require.Eventually(g.t, func() bool {
		var n int
		return g.data.QueryRow(`SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND objid = $1
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`, gateKey).Scan(&n) == nil && n == 1
	}, 20*time.Second, 10*time.Millisecond, "the migration began")
}

func (g *gate) open() {
	g.t.Helper()
	_, err := g.hold.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, gateKey)
	require.NoError(g.t, err)
}

// applying returns once a migration waits for the gate to be applied. The toolkit
// tries the migrations first and takes them back, so that try is let through:
// the statement that opens the gate is next in line for it.
func (g *gate) applying(kit appschema.Kit) {
	g.t.Helper()
	g.waiting()
	if _, tries := kit.(*postgres.Toolkit); !tries {
		return
	}
	_, err := g.hold.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1), pg_advisory_lock($1)`, gateKey)
	require.NoError(g.t, err)
	g.waiting()
}

// twoReleases is the application with release 1 in both environments and
// release 2 in dev: products from the first, carts and notes from the second.
// The second's first migration waits at the gate where one is closed.
func twoReleases(t *testing.T, platform, data *sql.DB, kit appschema.Kit) *promotion {
	t.Helper()
	ctx := context.Background()
	p := newPromotion(t, platform, data, kit)
	p.migration(1, "CREATE TABLE products (id bigint PRIMARY KEY)", "DROP TABLE products")
	_, err := p.svc.Release(ctx, theAdmin, "shop", "")
	require.NoError(t, err)
	_, err = p.svc.Promote(ctx, theAdmin, "shop", "dev", 0)
	require.NoError(t, err)
	p.migration(2, "SELECT pg_advisory_xact_lock(991); CREATE TABLE carts (id bigint PRIMARY KEY)", "DROP TABLE carts")
	p.migration(3, "CREATE TABLE notes (id bigint PRIMARY KEY)", "DROP TABLE notes")
	_, err = p.svc.Release(ctx, theAdmin, "shop", "")
	require.NoError(t, err)
	return p
}

func (p *promotion) fill(table string) {
	p.t.Helper()
	_, err := p.data.Exec("INSERT INTO " + table + " VALUES (1), (2)")
	require.NoError(p.t, err)
}

func (p *promotion) rows(table string) (n int) {
	p.t.Helper()
	require.NoError(p.t, p.data.QueryRow("SELECT count(*) FROM "+table).Scan(&n))
	return n
}

// inProd is the migrations the schema of prod has.
func (p *promotion) inProd() int {
	p.t.Helper()
	st, err := p.schema.StateIn(context.Background(), appschema.Target{Connection: conn, Source: devSch, Schema: prodSch})
	require.NoError(p.t, err)
	return st.Applied
}

// While a promotion runs its migrations, every other move of the application
// is refused at once and changes nothing; another application of the same
// database is not held up.
func TestMoves_OneAtATime_RealDB(t *testing.T) {
	onEach(t, func(t *testing.T, platform, data *sql.DB, kit appschema.Kit) {
		ctx := context.Background()
		p := twoReleases(t, platform, data, kit)
		p.fill(prodSch + ".products")
		p.migration(4, "CREATE TABLE later (id bigint PRIMARY KEY)", "DROP TABLE later")
		g := closeGate(t, data)
		first := make(chan error, 1)
		go func() {
			_, err := p.svc.Promote(ctx, theAdmin, "shop", "dev", 2)
			first <- err
		}()
		g.waiting()

		other := p.replica(platform)
		for name, move := range map[string]func(s *appsvc.Service) error{
			"promote":     func(s *appsvc.Service) error { _, err := s.Promote(ctx, theAdmin, "shop", "dev", 2); return err },
			"release":     func(s *appsvc.Service) error { _, err := s.Release(ctx, theAdmin, "shop", ""); return err },
			"roll back":   func(s *appsvc.Service) error { _, err := s.RollbackIn(ctx, theAdmin, "shop", "dev", 0); return err },
			"environment": func(s *appsvc.Service) error { _, err := s.RemoveEnvironment(ctx, theAdmin, "shop", "dev"); return err },
			"delete":      func(s *appsvc.Service) error { return s.Delete(ctx, theAdmin, "shop") },
		} {
			require.ErrorIs(t, move(other), application.ErrMoving, "%s on another replica", name)
			require.ErrorIs(t, move(p.svc), application.ErrMoving, "%s on the same one", name)
		}
		if tk, ok := kit.(*postgres.Toolkit); ok {
			ms, err := p.store.List(ctx, conn, prodSch)
			require.NoError(t, err)
			_, err = tk.Revert(ctx, postgres.ApplyOptions{Connection: conn, Schema: prodSch}, ms, 0)
			require.ErrorIs(t, err, application.ErrMoving, "and so is a migration applied or taken back beside the releases")
		}
		assert.False(t, p.exists(devSch+".later"), "a refused release applied nothing")
		uses := 1
		if platform == data {
			uses += 2 // the migration's own, and the test's at the gate
		}
		assert.Equal(t, uses, platform.Stats().InUse, "a move that runs for long takes its lock's connection and no other")

		mail := &application.Application{ID: appstore.NewID(), Name: "mail", OwnerEmail: "dana@example.com", CreatedBy: "dana@example.com"}
		require.NoError(t, p.apps.Create(ctx, mail))
		require.NoError(t, p.apps.SetSchema(ctx, mail.ID, application.HeldSchema{Connection: conn, Schema: "mail", AddedBy: "admin@example.com"}))
		_, err := other.Release(ctx, theAdmin, "mail", "")
		require.NoError(t, err, "another application of the same database moves meanwhile")

		g.open()
		require.NoError(t, <-first)
		assert.Equal(t, 2, p.prodRuns())
		assert.Equal(t, 3, p.inProd())
		assert.Equal(t, 2, p.rows(prodSch+".products"))
		_, err = other.Release(ctx, theAdmin, "shop", "")
		require.NoError(t, err, "and the next move goes ahead when it is done")
	})
}

// A rollback asked twice for one release that was looked at goes back once.
func TestRollback_OfWhatWasLookedAt_RealDB(t *testing.T) {
	onEach(t, func(t *testing.T, platform, data *sql.DB, kit appschema.Kit) {
		ctx := context.Background()
		p := twoReleases(t, platform, data, kit)
		p.migration(4, "CREATE TABLE stock (id bigint PRIMARY KEY)", "DROP TABLE stock")
		_, err := p.svc.Release(ctx, theAdmin, "shop", "")
		require.NoError(t, err)
		p.fill(devSch + ".carts")
		other := p.replica(platform)

		_, err = p.svc.RollbackShown(ctx, theAdmin, "shop", "dev", application.Back{Running: 3, Reverts: []int{}})
		require.ErrorContains(t, err, "migration 4 (m), which was not shown")
		assert.True(t, p.exists(devSch+".stock"))

		seen := application.Back{Running: 3, Reverts: []int{4}}
		_, err = p.svc.RollbackShown(ctx, theAdmin, "shop", "dev", seen)
		require.NoError(t, err)
		_, err = other.RollbackShown(ctx, theAdmin, "shop", "dev", seen)
		var newer *basedon.NewerError
		require.ErrorAs(t, err, &newer, "the second is told that release 2 runs now")
		assert.False(t, p.exists(devSch+".stock"))
		assert.Equal(t, 2, p.rows(devSch+".carts"), "and what release 2 made is there, with its rows")
	})
}

// A migration applied beside the releases is no release's to take back.
func TestRollback_LeavesWhatNoReleaseApplied_RealDB(t *testing.T) {
	onEach(t, func(t *testing.T, platform, data *sql.DB, kit appschema.Kit) {
		ctx := context.Background()
		p := twoReleases(t, platform, data, kit)
		_, err := p.svc.Promote(ctx, theAdmin, "shop", "dev", 0)
		require.NoError(t, err)
		p.migration(4, "CREATE TABLE stock (id bigint PRIMARY KEY)", "DROP TABLE stock")
		ms, err := p.store.List(ctx, conn, prodSch)
		require.NoError(t, err)
		_, err = kit.Apply(ctx, postgres.ApplyOptions{Connection: conn, Schema: prodSch}, ms)
		require.NoError(t, err)
		p.fill(prodSch + ".stock")
		p.fill(prodSch + ".carts")

		_, err = p.svc.RollbackIn(ctx, theAdmin, "shop", "prod", 0)
		require.ErrorContains(t, err, "schema shop_prod holds migration 4 (m), applied after the release that runs")
		assert.Equal(t, 2, p.prodRuns())
		assert.Equal(t, 2, p.rows(prodSch+".stock"))
		assert.Equal(t, 2, p.rows(prodSch+".carts"), "a refused rollback took nothing back")

		_, err = kit.Revert(ctx, postgres.ApplyOptions{Connection: conn, Schema: prodSch}, ms, 3)
		require.NoError(t, err)
		_, err = p.svc.RollbackIn(ctx, theAdmin, "shop", "prod", 0)
		require.NoError(t, err)
		assert.Equal(t, 1, p.inProd())
	})
}

// The platform's database ends the session the hold is on while a migration
// runs: the move stops before the next migration and records nothing, and the
// next one finishes it.
func TestMove_StopsWhenItsHoldEnds_RealDB(t *testing.T) {
	onEach(t, func(t *testing.T, platform, data *sql.DB, kit appschema.Kit) {
		ctx := context.Background()
		p := twoReleases(t, platform, data, kit)
		g := closeGate(t, data)
		first := make(chan error, 1)
		go func() {
			_, err := p.svc.Promote(ctx, theAdmin, "shop", "dev", 0)
			first <- err
		}()
		g.applying(kit)
		var ended int
		require.NoError(t, platform.QueryRow(`SELECT count(pg_terminate_backend(pid)) FROM pg_locks
			WHERE locktype = 'advisory' AND granted AND objid <> $1 AND classid <> 0
			  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
			  AND pid IN (SELECT pid FROM pg_stat_activity WHERE state = 'idle')`, gateKey).Scan(&ended))
		require.Equal(t, 1, ended, "the session the hold is on")
		g.open()
		err := <-first
		require.ErrorIs(t, err, application.ErrMoveLost)
		require.ErrorContains(t, err, "migrations [2] were applied before it and stay applied")
		assert.Equal(t, 1, p.prodRuns())
		assert.False(t, p.exists(prodSch+".notes"), "it went no further")

		done, err := p.replica(platform).Promote(ctx, theAdmin, "shop", "dev", 0)
		require.NoError(t, err)
		assert.Equal(t, []int{3}, done.Applied)
		assert.Equal(t, 2, p.prodRuns())
	})
}

// However two callers' promotions and rollbacks of prod fall together, prod's
// tables are the ones of the release it runs, and its rows are there.
func TestMoves_Together_RealDB(t *testing.T) {
	onEach(t, func(t *testing.T, platform, data *sql.DB, kit appschema.Kit) {
		ctx := context.Background()
		p := twoReleases(t, platform, data, kit)
		p.fill(prodSch + ".products")
		one, two := p.svc, p.replica(platform)
		for range 25 {
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = one.Promote(ctx, theAdmin, "shop", "dev", 0)
			}()
			_, _ = two.RollbackIn(ctx, theAdmin, "shop", "prod", 1)
			<-done
			a, err := p.svc.Find(ctx, "shop")
			require.NoError(t, err)
			rel, err := p.apps.Release(ctx, a.ID, a.Environments[1].Release)
			require.NoError(t, err)
			require.Equal(t, rel.MigrationVersion, p.inProd(), "release %d", rel.Number)
			require.Equal(t, 2, p.rows(prodSch+".products"))
		}
	})
}

// A rollback asked for twice without a name goes back once, and once more only
// when it says what it takes back; a release whose tables were taken back is
// not gone back to (#3584).
func TestRollback_AskedTwice_RealDB(t *testing.T) {
	onEach(t, func(t *testing.T, platform, data *sql.DB, kit appschema.Kit) {
		ctx := context.Background()
		p := twoReleases(t, platform, data, kit)
		p.migration(4, "CREATE TABLE stock (id bigint PRIMARY KEY)", "DROP TABLE stock")
		_, err := p.svc.Release(ctx, theAdmin, "shop", "")
		require.NoError(t, err)
		_, err = p.svc.Promote(ctx, theAdmin, "shop", "dev", 0)
		require.NoError(t, err)
		for env, schema := range map[string]string{"dev": devSch, "prod": prodSch} {
			p.fill(schema + ".carts")
			back, err := p.svc.RollbackIn(ctx, theAdmin, "shop", env, 0)
			require.NoError(t, err)
			_, err = p.replica(platform).RollbackIn(ctx, theAdmin, "shop", env, 0)
			require.ErrorContains(t, err, env+" was rolled back to release 2 last")
			same, err := p.svc.RollbackIn(ctx, theAdmin, "shop", env, 2)
			require.NoError(t, err)
			assert.Equal(t, back.Number, same.Number)
			assert.False(t, p.exists(schema+".stock"))
			assert.Equal(t, 2, p.rows(schema+".carts"), "what release 2 made is there, with its rows")
		}
		runs := p.prodRuns()
		_, err = p.svc.RollbackIn(ctx, theAdmin, "shop", "prod", 3)
		require.ErrorContains(t, err, "needs migration 4 (m), which schema shop_prod does not have")
		assert.Equal(t, runs, p.prodRuns())
		_, err = p.svc.RollbackShown(ctx, theAdmin, "shop", "prod", application.Back{Running: runs})
		require.NoError(t, err)
		assert.Equal(t, 1, p.inProd())
	})
}

// What was taken back beside the releases is applied again by promoting the
// release that runs (#3584).
func TestPromote_AgainAppliesWhatIsMissing_RealDB(t *testing.T) {
	onEach(t, func(t *testing.T, platform, data *sql.DB, kit appschema.Kit) {
		ctx := context.Background()
		p := twoReleases(t, platform, data, kit)
		_, err := p.svc.Promote(ctx, theAdmin, "shop", "dev", 0)
		require.NoError(t, err)
		_, err = kit.Revert(ctx, postgres.ApplyOptions{Connection: conn, Schema: prodSch}, p.devMigrations(), 2)
		require.NoError(t, err)
		require.Equal(t, 2, p.inProd())
		recorded := func() (n int) {
			require.NoError(t, platform.QueryRowContext(ctx, `SELECT count(*) FROM application_moves`).Scan(&n))
			return n
		}
		before := recorded()
		done, err := p.svc.Promote(ctx, theAdmin, "shop", "dev", 2)
		require.NoError(t, err)
		assert.Equal(t, before, recorded(), "prod did not move")
		assert.Equal(t, []int{3}, done.Applied)
		assert.Equal(t, 3, p.inProd())
		assert.Equal(t, 2, p.prodRuns())
	})
}

// A way back across a migration that runs outside a transaction (#3584): the
// function that uses the index cannot be tried without it.
func TestRollback_AcrossAConcurrentIndex_RealDB(t *testing.T) {
	testdb.OnAppDBTargets(t, func(t *testing.T) {
		ctx := context.Background()
		platform, data, tk := throughTheToolkit(t)
		p := twoReleases(t, platform, data, tk)
		put := func(version int, up, down string, transactional bool) {
			_, err := p.store.Put(ctx, postgres.Migration{
				Connection: conn, Schema: devSch, Version: version, Name: "m", Up: up, Down: down,
				Transactional: transactional, Checksum: postgres.ChecksumOf(up, down, transactional),
			})
			require.NoError(t, err)
		}
		put(4, "CREATE FUNCTION twice(n bigint) RETURNS bigint LANGUAGE sql IMMUTABLE AS 'SELECT n * 2'", "DROP FUNCTION twice(bigint)", true)
		put(5, "CREATE INDEX CONCURRENTLY notes_twice ON notes (twice(id))", "DROP INDEX CONCURRENTLY notes_twice", false)
		_, err := tk.Apply(ctx, postgres.ApplyOptions{Connection: conn, Schema: devSch}, p.devMigrations())
		require.NoError(t, err)
		_, err = p.svc.Release(ctx, theAdmin, "shop", "")
		require.NoError(t, err)
		_, err = p.svc.RollbackIn(ctx, theAdmin, "shop", "dev", 0)
		require.NoError(t, err)
		assert.True(t, p.exists(devSch+".notes"))
		assert.False(t, p.exists(devSch+".notes_twice"))
	})
}

func (p *promotion) devMigrations() []postgres.Migration {
	p.t.Helper()
	ms, err := p.store.List(context.Background(), conn, devSch)
	require.NoError(p.t, err)
	return ms
}
