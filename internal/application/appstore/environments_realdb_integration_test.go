//go:build integration

package appstore

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func envNames(a *application.Application) []string {
	out := []string{}
	for _, e := range a.Environments {
		out = append(out, e.Name)
	}
	return out
}

// Environments (#2696): a release lands in the environment named, only the
// last holds the parts' released versions, a promote is the environment's
// release moved, and a run resolves its environment's pin and variables in
// one statement.
func TestRealDB_EnvironmentsHoldTheirOwnRelease(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s, scripts := New(db), scriptstore.New(db)

	plain := &application.Application{Name: "plain", OwnerEmail: owner, CreatedBy: owner}
	require.NoError(t, s.Create(ctx, plain))
	got, err := s.Get(ctx, plain.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{DefaultEnvironment}, envNames(got), "one environment when none is named")

	app := &application.Application{
		Name: "shop", OwnerEmail: owner, CreatedBy: owner,
		Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}},
	}
	require.NoError(t, s.Create(ctx, app))
	api := newScript(ctx, t, scripts, "shop-api")
	require.NoError(t, s.AddPart(ctx, app.ID, application.Part{Kind: application.KindScript, ID: api.ID, AddedBy: owner}))

	rel := application.Release{
		Action: application.ActionRelease, CreatedBy: owner,
		Pins: []application.Pin{{Kind: application.KindScript, PartID: api.ID, Version: 1}},
	}
	first, err := s.Record(ctx, app.ID, application.Recorded{Release: rel, Environment: "dev"})
	require.NoError(t, err)
	assert.Equal(t, 1, first.Number)
	got, err = s.Get(ctx, app.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, got.Environments[0].Release)
	assert.Equal(t, 0, got.Environments[1].Release)
	assert.Equal(t, 0, got.CurrentRelease, "a release in dev is not what /endpoints serves")
	held, err := scripts.GetByID(ctx, api.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, held.ReleasedVersion, "dev's release holds no part")

	saveVersion(ctx, t, scripts, api, "def main():\n    return 2\n")
	rel.Pins = []application.Pin{{Kind: application.KindScript, PartID: api.ID, Version: 2}}
	second, err := s.Record(ctx, app.ID, application.Recorded{Release: rel, Environment: "dev", After: 1})
	require.NoError(t, err)
	assert.Equal(t, 2, second.Number)
	_, err = s.Record(ctx, app.ID, application.Recorded{Release: rel, Environment: "dev", After: 1})
	require.ErrorIs(t, err, application.ErrStale)

	// Promote release 1 to prod: prod now holds the script at version 1.
	require.NoError(t, s.SetEnvironmentRelease(ctx, app.ID, application.Move{Environment: "prod", Number: 1, Expect: 0, By: owner, Action: application.MovePromote}))
	require.ErrorIs(t, s.SetEnvironmentRelease(ctx, app.ID, application.Move{Environment: "prod", Number: 2, Expect: 0, By: owner}), application.ErrStale)
	got, err = s.Get(ctx, app.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, got.CurrentRelease)
	held, err = scripts.GetByID(ctx, api.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, held.ReleasedVersion)

	// A third environment between the two, and variables over the defaults.
	require.NoError(t, s.AddEnvironment(ctx, app.ID, application.Environment{Name: "stage", WhoMayRelease: "people", ReleasedOnly: true}, "dev"))
	require.ErrorIs(t, s.AddEnvironment(ctx, app.ID, application.Environment{Name: "stage"}, "dev"), application.ErrNameTaken)
	got, err = s.Get(ctx, app.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"dev", "stage", "prod"}, envNames(got))
	assert.Equal(t, "people", got.Environments[1].WhoMayRelease)
	assert.True(t, got.Environments[1].ReleasedOnly)
	assert.Equal(t, "anyone", got.Environments[0].WhoMayRelease)
	names, err := s.EnvironmentNames(ctx, api.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"dev", "stage", "prod"}, names)

	require.NoError(t, s.SaveVariable(ctx, app.ID, application.VariableChange{Name: "API_BASE", Set: map[string]string{"": "https://sandbox.example.com"}, By: owner}))
	require.NoError(t, s.SaveVariable(ctx, app.ID, application.VariableChange{Name: "API_BASE", Set: map[string]string{"prod": "https://pay.example.com"}, By: owner}))
	require.NoError(t, s.SaveVariable(ctx, app.ID, application.VariableChange{Name: "KEY", Set: map[string]string{"stage": "{{secret:k}}"}, By: owner}))
	require.NoError(t, s.SaveVariable(ctx, app.ID, application.VariableChange{Name: "API_BASE", Set: map[string]string{"prod": "https://pay2.example.com"}, By: owner}))

	dev, err := s.ForScript(ctx, api.ID, "dev")
	require.NoError(t, err)
	assert.Equal(t, appenv.Script{OK: true, Environment: "dev", Version: 2, Variables: map[string]string{"API_BASE": "https://sandbox.example.com"}}, *dev)
	last, err := s.ForScript(ctx, api.ID, "")
	require.NoError(t, err)
	assert.Equal(t, appenv.Script{OK: true, Environment: "prod", Version: 1, Variables: map[string]string{"API_BASE": "https://pay2.example.com"}, Last: true}, *last)
	named, err := s.ForScript(ctx, api.ID, "prod")
	require.NoError(t, err)
	assert.True(t, named.Last, "prod named is the last environment, which runs what \"\" does (#2709)")
	stage, err := s.ForScript(ctx, api.ID, "stage")
	require.NoError(t, err)
	assert.Equal(t, 0, stage.Version, "stage runs no release yet")
	assert.Equal(t, "{{secret:k}}", stage.Variables["KEY"])
	// A draft runs in the first environment, of the application holding its
	// script or of the one it names (#3068).
	firstOf, err := s.ForScript(ctx, api.ID, appenv.First)
	require.NoError(t, err)
	assert.Equal(t, *dev, *firstOf)
	draft, err := s.ForApplication(ctx, app.ID, appenv.First)
	require.NoError(t, err)
	assert.Equal(t, appenv.Script{OK: true, Environment: "dev", Variables: dev.Variables}, *draft)
	lastOf, err := s.ForApplication(ctx, app.ID, "")
	require.NoError(t, err)
	assert.Equal(t, "prod", lastOf.Environment)
	assert.Equal(t, "https://pay2.example.com", lastOf.Variables["API_BASE"])
	_, err = s.ForApplication(ctx, app.ID, "qa")
	require.ErrorIs(t, err, appenv.ErrNoEnvironment)
	_, err = s.ForScript(ctx, api.ID, "qa")
	require.ErrorIs(t, err, appenv.ErrNoEnvironment)
	none, err := s.ForScript(ctx, "00000000-0000-0000-0000-000000000000", "")
	require.NoError(t, err)
	assert.False(t, none.OK)

	require.NoError(t, s.SaveVariable(ctx, app.ID, application.VariableChange{Name: "API_BASE", Remove: []string{"prod"}, By: owner}))
	last, err = s.ForScript(ctx, api.ID, "")
	require.NoError(t, err)
	assert.Equal(t, "https://sandbox.example.com", last.Variables["API_BASE"], "the default once prod's own is removed")

	require.NoError(t, s.SetEnvironmentRules(ctx, app.ID, "stage", application.EnvironmentRules{WhoMayRelease: new("anyone")}, owner))
	require.ErrorIs(t, s.SetEnvironmentRules(ctx, app.ID, "qa", application.EnvironmentRules{ReleasedOnly: new(true)}, owner), appenv.ErrNoEnvironment)
	require.NoError(t, s.RemoveEnvironment(ctx, app.ID, "stage"))
	require.ErrorIs(t, s.RemoveEnvironment(ctx, app.ID, "stage"), appenv.ErrNoEnvironment)
	vars, err := s.Variables(ctx, app.ID)
	require.NoError(t, err)
	assert.Len(t, vars, 1, "stage's variables go with it")
	list, err := s.List(ctx)
	require.NoError(t, err)
	for _, a := range list {
		if a.ID == app.ID {
			assert.Equal(t, []string{"dev", "prod"}, envNames(&a))
		}
	}
}

// Each environment its own schema (#2709): an environment added with a
// schema and run role holds that schema, the run role of the schema an
// environment runs in is the one read for it, and removing the environment
// takes its run role, never the application's own.
func TestRealDB_EnvironmentSchemasAndRunRoles(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := New(db)
	app := &application.Application{Name: "orders-app", OwnerEmail: owner, CreatedBy: owner}
	require.NoError(t, s.Create(ctx, app))
	require.NoError(t, s.SetSchema(ctx, app.ID, application.HeldSchema{
		Connection: "orders", Schema: "orders", AddedBy: owner, Role: "orders_run", SealedPassword: "sealed-prod",
	}))
	dev := application.Environment{Name: "dev", Schema: "orders_dev", UpdatedBy: owner, Held: &application.HeldSchema{
		Connection: "orders", Schema: "orders_dev", Role: "orders_dev_run", SealedPassword: "sealed-dev",
	}}
	require.NoError(t, s.AddEnvironment(ctx, app.ID, dev, ""))

	got, err := s.Get(ctx, app.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"dev", DefaultEnvironment}, envNames(got))
	assert.Equal(t, "orders_dev", got.Environments[0].Schema)

	held, err := s.Holding(ctx, "orders", "orders_dev")
	require.NoError(t, err)
	assert.Equal(t, app.ID, held.ID, "an environment's schema is held by its application")
	_, err = s.Holding(ctx, "orders", "orders_qa")
	require.ErrorIs(t, err, application.ErrNotFound)

	for env, want := range map[string]string{"dev": "orders_dev_run", "": "orders_run", DefaultEnvironment: "orders_run"} {
		rr, err := s.RunRoleIn(ctx, app.ID, env)
		require.NoError(t, err, env)
		assert.Equal(t, want, rr.Role, "environment %q", env)
	}
	first, err := s.RunRoleIn(ctx, app.ID, appenv.First)
	require.NoError(t, err)
	assert.Equal(t, "orders_dev_run", first.Role, "a draft runs in the first environment")
	_, err = s.RunRoleIn(ctx, app.ID, "staging")
	require.ErrorIs(t, err, application.ErrNoRunRole, "an environment the application lacks has no run role")
	own, err := s.RunRoleOf(ctx, app.ID)
	require.NoError(t, err)
	assert.Equal(t, "orders_run", own.Role)

	require.NoError(t, s.RemoveEnvironment(ctx, app.ID, "dev"))
	_, err = s.Holding(ctx, "orders", "orders_dev")
	require.ErrorIs(t, err, application.ErrNotFound)
	var roles int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM application_run_roles WHERE application_id = $1`, app.ID).Scan(&roles))
	assert.Equal(t, 1, roles, "the removed environment's run role went with it, the application's stayed")
}

// An environment moved off a shared schema records its own schema and run
// role in one transaction (#3151).
func TestRealDB_SetEnvironmentSchema(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := New(db)
	app := &application.Application{Name: "shop", OwnerEmail: owner, CreatedBy: owner}
	require.NoError(t, s.Create(ctx, app))
	require.NoError(t, s.SetSchema(ctx, app.ID, application.HeldSchema{
		Connection: "orders", Schema: "orders", AddedBy: owner, Role: "orders_run", SealedPassword: "sealed-prod",
	}))
	require.NoError(t, s.AddEnvironment(ctx, app.ID, application.Environment{Name: "staging", UpdatedBy: owner}, ""))
	got, err := s.Get(ctx, app.ID)
	require.NoError(t, err)
	require.Empty(t, got.Environments[0].Schema, "staging shares the application's schema")

	require.NoError(t, s.SetEnvironmentSchema(ctx, app.ID, "staging", application.HeldSchema{
		Connection: "orders", Schema: "orders_staging", Role: "orders_staging_run", SealedPassword: "sealed-staging",
	}, "admin@example.com"))
	got, err = s.Get(ctx, app.ID)
	require.NoError(t, err)
	assert.Equal(t, "orders_staging", got.Environments[0].Schema)
	rr, err := s.RunRoleIn(ctx, app.ID, "staging")
	require.NoError(t, err)
	assert.Equal(t, "orders_staging_run", rr.Role)
	prod, err := s.RunRoleIn(ctx, app.ID, "")
	require.NoError(t, err)
	assert.Equal(t, "orders_run", prod.Role, "the last environment keeps the application's role")
	held, err := s.Holding(ctx, "orders", "orders_staging")
	require.NoError(t, err)
	assert.Equal(t, app.ID, held.ID)

	err = s.SetEnvironmentSchema(ctx, app.ID, "qa", application.HeldSchema{Connection: "orders", Schema: "orders_qa", Role: "r"}, owner)
	require.Error(t, err, "an environment the application lacks")
}

// A promotion that says which release was looked at moves nothing when the
// environment it comes from runs another one by then (#3584).
func TestRealDB_PromoteWhatWasLookedAt(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := New(db)
	app := &application.Application{Name: "shop", OwnerEmail: owner, CreatedBy: owner, Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}}}
	require.NoError(t, s.Create(ctx, app))
	api := newScript(ctx, t, scriptstore.New(db), "shop-api")
	require.NoError(t, s.AddPart(ctx, app.ID, application.Part{Kind: application.KindScript, ID: api.ID, AddedBy: owner}))
	for after := range 2 {
		_, err := s.Record(ctx, app.ID, application.Recorded{After: after, Environment: "dev", Release: application.Release{
			Action: application.ActionRelease, CreatedBy: owner, Pins: []application.Pin{{Kind: application.KindScript, PartID: api.ID, Version: 1}},
		}})
		require.NoError(t, err)
	}
	require.NoError(t, s.SetEnvironmentRelease(ctx, app.ID, application.Move{Environment: "dev", Number: 1, Expect: 2, By: owner, Action: application.ActionRollback}))
	promote := func(release int) error {
		return s.SetEnvironmentRelease(ctx, app.ID, application.Move{Environment: "prod", From: "dev", Number: release, By: owner, Action: application.MovePromote})
	}
	err := testdb.Meanwhile(t, db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE application_environments SET release = 2 WHERE application_id = $1 AND name = 'dev'`, app.ID)
		return err
	}, func() error { return promote(1) })
	newer, ok := errors.AsType[*basedon.NewerError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, []any{"dev", 1, 2, owner}, []any{newer.Of, newer.Asked, newer.Current, newer.By})
	got, err := s.Get(ctx, app.ID)
	require.NoError(t, err)
	assert.Zero(t, got.Environments[1].Release, "prod did not move")

	require.NoError(t, promote(2))
	require.ErrorIs(t, s.SetEnvironmentRelease(ctx, app.ID, application.Move{Environment: "prod", From: "qa", Number: 1, Expect: 2, By: owner}), appenv.ErrNoEnvironment)
}

// The approval of a promotion is used in its transaction (#3753): when it
// cannot be used the environment does not move and the history has no row of it.
func TestRealDB_AMoveAndItsApprovalAreOne(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := New(db)
	app := &application.Application{Name: "shop", OwnerEmail: owner, CreatedBy: owner, Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}}}
	require.NoError(t, s.Create(ctx, app))
	_, err := s.Record(ctx, app.ID, application.Recorded{Environment: "dev", Release: application.Release{Action: application.ActionRelease, CreatedBy: owner}})
	require.NoError(t, err)
	moved := func() (release, rows int) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT release, (SELECT count(*) FROM application_moves WHERE application_id = $1 AND environment = 'prod')
			FROM application_environments WHERE application_id = $1 AND name = 'prod'`, app.ID).Scan(&release, &rows))
		return release, rows
	}
	used := errors.New("the approval was used already")
	move := application.Move{Environment: "prod", From: "dev", Number: 1, By: owner, Action: application.MovePromote}
	move.Spend = func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE applications SET description = 'spent' WHERE id = $1`, app.ID)
		require.NoError(t, err)
		return used
	}
	require.ErrorIs(t, s.SetEnvironmentRelease(ctx, app.ID, move), used)
	release, rows := moved()
	assert.Equal(t, [2]int{}, [2]int{release, rows})
	got, err := s.Get(ctx, app.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Description, "what the approval wrote is undone with the move")

	move.Spend = func(context.Context, *sql.Tx) error { return nil }
	require.NoError(t, s.SetEnvironmentRelease(ctx, app.ID, move))
	release, rows = moved()
	assert.Equal(t, [2]int{1, 1}, [2]int{release, rows})
}
