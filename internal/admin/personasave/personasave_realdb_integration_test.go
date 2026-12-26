//go:build integration

package personasave_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/personasave"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/personacfg"
	"github.com/txn2/mcp-data-platform/internal/platform/storeresync"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
)

const (
	ada  = "ada@example.com"
	ben  = "ben@example.com"
	cy   = "cy@example.com"
	boss = "boss@example.com"
)

// fromFile are the personas of the configuration file. Nobody has the roles
// its administrators have.
var fromFile = map[string]personacfg.PersonaDef{
	"finance": {DisplayName: "Finance", Roles: []string{"finance"}},
	"admin":   {DisplayName: "Administrators", Roles: []string{"nobody-has-it"}},
}

// replica is one running platform over the database the others share.
type replica struct {
	*personasave.Saver
	db     *sql.DB
	people *people.Service
	reg    *persona.Registry
	told   int
}

func start(t *testing.T, db *sql.DB, file map[string]personacfg.PersonaDef, mapping map[string]string) *replica {
	t.Helper()
	ctx := context.Background()
	saved, src := personastore.NewPostgresStore(db), storeresync.Sources{File: personasave.SourceFile, Database: personasave.SourceDatabase, Both: personasave.SourceBoth}
	reg := persona.NewRegistry()
	reg.SetRoleMapping(mapping)
	for name, def := range file {
		require.NoError(t, reg.Register(def.ToPersona(name, src.File)))
	}
	current := func(ctx context.Context, reg *persona.Registry) {
		storeresync.Personas[personastore.Definition](ctx, saved, reg, file, src)
	}
	current(ctx, reg)
	store := people.NewStore(db)
	svc := &people.Service{Store: store, Resolver: people.NewResolver(store), Registry: reg, AdminPersona: "admin", Hold: store.Hold, Current: current}
	require.NoError(t, svc.Resolver.Reload(ctx))
	r := &replica{db: db, people: svc, reg: reg}
	r.Saver = &personasave.Saver{
		Registry: reg, Store: saved, AdminPersona: "admin", Keep: svc.KeepAnAdmin, Announce: func() { r.told++ },
		File: func(name string) *persona.Persona {
			def, ok := file[name]
			if !ok {
				return nil
			}
			return def.ToPersona(name, src.File)
		},
		Versions: func(ctx context.Context, name string) ([]configlog.Latest, error) {
			return configlog.Versions(ctx, db, configlog.KindPersona, name)
		},
	}
	return r
}

func admins(roles ...string) *persona.Persona {
	return &persona.Persona{Name: "admin", DisplayName: "Administrators", Roles: roles, Priority: 100}
}

func analysts(priority int, roles ...string) *persona.Persona {
	return &persona.Persona{Name: "analyst", DisplayName: "Analysts", Roles: roles, Priority: priority}
}

// newDB has ada, who has the role "admins", ben with "ops" and cy with neither,
// and stores the two personas.
func newDB(t *testing.T, stored ...*persona.Persona) *sql.DB {
	t.Helper()
	db := testdb.New(t)
	_, err := db.ExecContext(context.Background(), `INSERT INTO users (email, roles, confirmed, email_verified) VALUES
		('ada@example.com', '["admins"]', true, true), ('ben@example.com', '["ops"]', true, true), ('cy@example.com', '["analysts"]', true, true)`)
	require.NoError(t, err)
	for _, p := range stored {
		require.NoError(t, personastore.NewPostgresStore(db).Set(context.Background(), personastore.DefinitionFromPersona(p, boss)))
	}
	return db
}

func versionOf(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	found, err := configlog.Versions(context.Background(), db, configlog.KindPersona, name)
	require.NoError(t, err)
	if len(found) == 0 {
		return configlog.NeverChanged
	}
	return found[0].Version
}

func rolesOf(t *testing.T, db *sql.DB, name string) []string {
	t.Helper()
	def, err := personastore.NewPostgresStore(db).Get(context.Background(), name)
	require.NoError(t, err)
	return def.Roles
}

func lastAdministrator(err error) bool {
	refused, ok := errors.AsType[*people.RefusalError](err)
	return ok && refused.Code == people.RefusedLastAdmin
}

// administrators counts who could administer, as a replica that starts now
// would judge it.
func administrators(t *testing.T, db *sql.DB, file map[string]personacfg.PersonaDef, mapping map[string]string) int {
	t.Helper()
	fresh, n := start(t, db, file, mapping), 0
	everyone, err := fresh.people.Store.People(context.Background())
	require.NoError(t, err)
	draft := fresh.people.Draft(context.Background(), people.Change{})
	for _, p := range everyone {
		if draft.Administers(p) {
			n++
		}
	}
	return n
}

func TestAStaleSaveChangesNothing_RealDB(t *testing.T) {
	db := newDB(t, admins("admins"), analysts(10, "analysts"))
	one, two := start(t, db, nil, nil), start(t, db, nil, nil)
	ctx := context.Background()
	opened := versionOf(t, db, "analyst")
	require.NoError(t, one.Save(basedon.With(ctx, opened), analysts(10, "analysts", "first"), ada))

	err := two.Save(basedon.With(ctx, opened), analysts(10, "analysts", "second"), ben)
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, ada, stale.By)
	assert.Equal(t, []string{"analysts", "first"}, rolesOf(t, db, "analyst"))
	served, _ := two.reg.Get("analyst")
	assert.NotContains(t, served.Roles, "second")
	assert.Zero(t, two.told, "the other replicas hear of no change")

	require.ErrorAs(t, two.Delete(basedon.With(ctx, opened), "analyst", ben), &stale)
	assert.Equal(t, []string{"analysts", "first"}, rolesOf(t, db, "analyst"))
}

func TestAChangeOfSeveralIsRefusedWhole_RealDB(t *testing.T) {
	db := newDB(t, admins("admins"), analysts(10, "analysts"))
	r, ctx := start(t, db, nil, nil), context.Background()
	opened := versionOf(t, db, "analyst")
	require.NoError(t, r.Save(ctx, analysts(10, "analysts", "newer"), ada))

	raised := admins("admins", "raised")
	err := r.Apply(ctx, ben, "", personasave.Item{Persona: raised, Version: versionOf(t, db, "admin")}, personasave.Item{Persona: analysts(20), Version: opened})
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, []string{"admins"}, rolesOf(t, db, "admin"), "the first is not stored without the second")
	assert.Equal(t, []string{"analysts", "newer"}, rolesOf(t, db, "analyst"))
}

func TestOfManySavesOfOneVersionOneIsStored_RealDB(t *testing.T) {
	db := newDB(t, admins("admins"), analysts(10, "analysts"))
	replicas := []*replica{start(t, db, nil, nil), start(t, db, nil, nil)}
	opened, errs := versionOf(t, db, "analyst"), make([]error, 6)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			errs[i] = replicas[i%2].Save(basedon.With(context.Background(), opened), analysts(20+i, "analysts"), ada)
		})
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		if err == nil {
			saved++
			continue
		}
		var stale *basedon.StaleError
		require.ErrorAs(t, err, &stale)
	}
	assert.Equal(t, 1, saved)
}

func TestNoWayLeavesNobodyToAdminister_RealDB(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name string
		// of is the administrator persona there is; ada alone has it unless
		// mapping or before says otherwise.
		of      *persona.Persona
		file    map[string]personacfg.PersonaDef
		mapping map[string]string
		before  func(*replica) error
		do      func(*replica) error
	}{
		{name: "the persona loses its role", do: func(r *replica) error { return r.Save(ctx, admins("nobody-has-it"), ada) }},
		{name: "the persona loses every role", do: func(r *replica) error { return r.Save(ctx, admins(), ada) }},
		{name: "another persona takes the role with a higher priority", do: func(r *replica) error {
			return r.Save(ctx, analysts(200, "admins"), ada)
		}},
		{name: "several personas change at once", do: func(r *replica) error {
			return r.Apply(ctx, ada, "", personasave.Item{Persona: analysts(10, "x")}, personasave.Item{Persona: admins("x")})
		}},
		{name: "the stored persona goes and the file's serves", file: fromFile, do: func(r *replica) error { return r.Delete(ctx, "admin", ada) }},
		{name: "a user gets No access", do: func(r *replica) error { return r.people.SetNoAccess(ctx, ada, true, ada) }},
		{name: "a user is deleted", do: func(r *replica) error {
			return r.people.Delete(ctx, ada, func(context.Context) error { t.Error("deleted"); return nil })
		}},
		{name: "several users at once", of: admins("admins", "ops"), do: func(r *replica) error {
			_, err := r.people.EditAccess(ctx, people.Edit{People: []string{ada, ben}, NoAccess: new(true), By: ada})
			return err
		}},
		{
			name: "a persona given by hand is taken", of: admins("x"),
			before: func(r *replica) error { return r.people.AssignPersonas(ctx, cy, []string{"admin"}, ada) },
			do:     func(r *replica) error { return r.people.ReturnToIdentityProvider(ctx, cy) },
		},
		{
			name: "a role given by hand is taken", of: admins("x"),
			before: func(r *replica) error { return r.people.AddRole(ctx, cy, "x", ada) },
			do:     func(r *replica) error { return r.people.RemoveRole(ctx, cy, "x") },
		},
		{
			name: "only the mapping gives it, and its user loses access", of: admins(), mapping: map[string]string{"ops": "admin"},
			do: func(r *replica) error { return r.people.SetNoAccess(ctx, ben, true, ada) },
		},
		{
			name: "the role that stays is mapped to another persona", of: admins("admins", "ops"), mapping: map[string]string{"admins": "analyst"},
			do: func(r *replica) error { return r.Save(ctx, admins("admins"), ada) },
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.of == nil {
				c.of = admins("admins")
			}
			db := newDB(t, c.of, analysts(10, "analysts"))
			r := start(t, db, c.file, c.mapping)
			if c.before != nil {
				require.NoError(t, c.before(r))
			}
			was, version := administrators(t, db, c.file, c.mapping), versionOf(t, db, "admin")
			require.Positive(t, was)
			err := c.do(r)
			assert.True(t, lastAdministrator(err), "%v", err)
			assert.Equal(t, was, administrators(t, db, c.file, c.mapping))
			assert.Equal(t, version, versionOf(t, db, "admin"), "nothing was stored")
		})
	}
}

// The mapping of the configuration file counts as an administrator, too.
func TestTheRoleMappingKeepsAnAdministrator_RealDB(t *testing.T) {
	mapping := map[string]string{"ops": "admin"}
	db := newDB(t, admins("admins"))
	require.NoError(t, start(t, db, nil, mapping).Save(context.Background(), admins(), ada))
	assert.Equal(t, 1, administrators(t, db, nil, mapping))
}

func TestTheAdministratorPersonaStaysWhatItIs_RealDB(t *testing.T) {
	db := newDB(t, admins("admins", "ops"))
	r, ctx := start(t, db, nil, nil), context.Background()
	require.ErrorIs(t, r.Delete(ctx, "admin", ada), personasave.ErrAdminPersona)
	external := admins("admins", "ops")
	external.External = true
	var invalid *personasave.InvalidError
	require.ErrorAs(t, r.Save(ctx, external, ada), &invalid)
	assert.Equal(t, 2, administrators(t, db, nil, nil))
}

// Two replicas each take one of the last two administrators away at the same
// moment. Neither has heard of what the other does.
func TestTwoChangesAtOnceLeaveAnAdministrator_RealDB(t *testing.T) {
	ctx := context.Background()
	noAda := func(r *replica) error { return r.people.SetNoAccess(ctx, ada, true, boss) }
	onlyAdmins := func(r *replica) error { return r.Save(ctx, admins("admins"), boss) }
	onlyOps := func(r *replica) error { return r.Save(ctx, admins("ops"), boss) }
	for name, pair := range map[string][2]func(*replica) error{
		"persona and user": {onlyAdmins, noAda},
		"two personas":     {onlyAdmins, func(r *replica) error { return r.Save(ctx, analysts(200, "admins"), boss) }},
		"user deleted": {onlyOps, func(r *replica) error {
			return r.people.Delete(ctx, ben, func(ctx context.Context) error {
				if _, err := r.db.ExecContext(ctx, `DELETE FROM users WHERE email = $1`, ben); err != nil {
					return fmt.Errorf("deleting: %w", err)
				}
				return nil
			})
		}},
		"two users": {noAda, func(r *replica) error { return r.people.SetNoAccess(ctx, ben, true, boss) }},
	} {
		t.Run(name, func(t *testing.T) {
			db := newDB(t, admins("admins", "ops"), analysts(10, "analysts"))
			replicas, errs := []*replica{start(t, db, nil, nil), start(t, db, nil, nil)}, make([]error, 2)
			var wg sync.WaitGroup
			for i, change := range pair {
				wg.Go(func() { errs[i] = change(replicas[i]) })
			}
			wg.Wait()
			refused := 0
			for _, err := range errs {
				if lastAdministrator(err) {
					refused++
				} else {
					require.NoError(t, err)
				}
			}
			assert.Equal(t, 1, refused, "%v", errs)
			assert.Equal(t, 1, administrators(t, db, nil, nil))
		})
	}
}

// Another process has the lock of a change of access: a save waits for it.
func TestASaveWaitsForAnotherProcess_RealDB(t *testing.T) {
	db := newDB(t, admins("admins"), analysts(10, "analysts"))
	r := start(t, db, nil, nil)
	release, err := people.NewStore(db).Hold(context.Background())
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- r.Save(context.Background(), analysts(11, "analysts"), ada) }()
	select {
	case err := <-done:
		release()
		t.Fatalf("saved while another change was being made: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	release()
	require.NoError(t, <-done)
}

func TestAPersonaOfTheFileCannotBeDeleted_RealDB(t *testing.T) {
	db := newDB(t, admins("admins"))
	r, ctx := start(t, db, fromFile, nil), context.Background()
	require.ErrorIs(t, r.Delete(ctx, "finance", ada), personasave.ErrFileOnly)
	assert.Zero(t, r.told)

	require.NoError(t, r.Save(ctx, &persona.Persona{Name: "finance", DisplayName: "Money", Roles: []string{"money"}}, ada))
	served, _ := r.reg.Get("finance")
	assert.Equal(t, personasave.SourceBoth, served.Source)
	require.NoError(t, r.Delete(ctx, "finance", ada))
	served, ok := r.reg.Get("finance")
	require.True(t, ok, "the one of the file serves again")
	assert.Equal(t, "Finance", served.DisplayName)
	assert.Equal(t, personasave.SourceFile, served.Source)
	require.ErrorIs(t, r.Delete(ctx, "finance", ada), personasave.ErrFileOnly)
	require.ErrorIs(t, r.Delete(ctx, "never-was", ada), personastore.ErrNotFound)
}
