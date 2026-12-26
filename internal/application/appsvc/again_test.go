package appsvc

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// The same move asked for twice, as after a call whose answer was lost, and a
// caller that goes while its move runs (#3584).

// threeReleases is an application whose dev and prod both run release 3.
func threeReleases(t *testing.T) (*Service, *memStore) {
	t.Helper()
	svc, store := envFixture(t)
	for range 3 {
		_, err := svc.Release(context.Background(), admin, "shop", "")
		require.NoError(t, err)
	}
	_, err := svc.Promote(context.Background(), admin, "shop", "dev", 0)
	require.NoError(t, err)
	return svc, store
}

func runs(t *testing.T, svc *Service, env string) int {
	t.Helper()
	a, err := svc.Find(context.Background(), "shop")
	require.NoError(t, err)
	e, _, ok := a.EnvironmentNamed(env)
	require.True(t, ok)
	return e.Release
}

func TestRollback_AskedTwiceGoesBackOnce(t *testing.T) {
	ctx := context.Background()
	for _, env := range []string{"dev", "prod"} {
		t.Run(env, func(t *testing.T) {
			svc, store := threeReleases(t)
			first, err := svc.RollbackIn(ctx, admin, "shop", env, 0)
			require.NoError(t, err)
			now := runs(t, svc, env)

			_, err = svc.RollbackIn(ctx, admin, "shop", env, 0)
			var no *RefusedError
			require.ErrorAs(t, err, &no)
			assert.ErrorContains(t, err, env+" was rolled back to release 2 last")
			_, err = svc.RollbackShown(ctx, admin, "shop", env, application.Back{Running: 3})
			var newer *basedon.NewerError
			require.ErrorAs(t, err, &newer, "the release it takes back does not run any more")
			same, err := svc.RollbackIn(ctx, admin, "shop", env, 2)
			require.NoError(t, err)
			assert.Equal(t, first.Number, same.Number, "it is answered with the one that was made")
			assert.Equal(t, now, runs(t, svc, env), "nothing moved")

			back, err := svc.RollbackShown(ctx, admin, "shop", env, application.Back{Running: now})
			require.NoError(t, err, "a second one that says what it takes back goes on")
			if env == "prod" {
				assert.Equal(t, 1, back.Restored, "to the release before the one that was restored, not to the one just taken back")
				assert.Len(t, store.releases["app_shop"], 5)
			} else {
				assert.Equal(t, 1, runs(t, svc, env))
			}
		})
	}
}

// A rollback after a release or a promotion is asked for as before.
func TestRollback_AfterAnotherMoveNeedsNoNames(t *testing.T) {
	ctx := context.Background()
	svc, _ := threeReleases(t)
	for _, env := range []string{"dev", "prod"} {
		_, err := svc.RollbackIn(ctx, admin, "shop", env, 1)
		require.NoError(t, err)
	}
	last, err := svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)
	_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err)
	for _, env := range []string{"dev", "prod"} {
		_, err := svc.RollbackIn(ctx, admin, "shop", env, 0)
		require.NoError(t, err, env)
		assert.NotEqual(t, last.Number, runs(t, svc, env))
	}
}

// Promoting what an environment runs already does what a promotion does beside
// moving it, and records nothing.
func TestPromote_AgainFinishesWhatWasLeft(t *testing.T) {
	ctx := context.Background()
	svc, sites := siteEnvFixture(t)
	_, err := svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)
	sites.failPin = errors.New("the site is busy")
	_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
	require.ErrorContains(t, err, "site shop-web/prod was not pointed at release 5, which promoting release 1 again does (in the portal: the menu of prod)")
	var left *application.SiteLeftError
	require.ErrorAs(t, err, &left)
	assert.Equal(t, 1, runs(t, svc, "prod"))

	sites.failPin, sites.pins = nil, nil
	done, err := svc.Promote(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err)
	assert.Equal(t, Promoted{From: "dev", To: "prod", Release: 1, Replaced: 1, Applied: []int{}}, *done)
	assert.Equal(t, []pinCall{{admin.Email, "shop-web", "prod", 5}}, sites.pins)

	people := releasepolicy.People
	_, err = svc.SetEnvironmentRules(ctx, admin, "shop", "prod", application.EnvironmentRules{WhoMayRelease: &people})
	require.NoError(t, err)
	moves := &fakeMoves{}
	svc.MoveApprovals = moves
	sites.pins = nil
	_, err = svc.Promote(ctx, application.Actor{Email: admin.Email, Admin: true, Agent: true}, "shop", "dev", 0)
	require.ErrorContains(t, err, "prod already runs release 1")
	assert.Empty(t, sites.pins)
	var waits *MoveWaitingError
	assert.NotErrorAs(t, err, &waits, "a person is not asked about a move of nothing")
}

// goneAfter is a schema whose caller goes when the migrations are applied.
type goneAfter struct {
	*fakeSchema
	leave func()
}

func (g goneAfter) ApplyIn(ctx context.Context, at appschema.Target, actor string, upTo int) (*appschema.Applied, error) {
	done, err := g.fakeSchema.ApplyIn(ctx, at, actor, upTo)
	g.leave()
	return done, err
}

// strictRoles grants nothing to a caller that is gone, as the database does.
type strictRoles struct{ *fakeRoles }

func (r strictRoles) GrantRunRole(ctx context.Context, connection, schema string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("granting: %w", err)
	}
	return r.fakeRoles.GrantRunRole(ctx, connection, schema)
}

// What a release applied can be used although its caller has gone: the run role
// is granted the new tables, and the release is recorded.
func TestMoves_TheCallerGoesAfterTheMigrations(t *testing.T) {
	f := schemaEnvFixture(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	roles := &fakeRoles{}
	f.svc.Schema, f.svc.Roles = goneAfter{fakeSchema: f.schema, leave: leave}, strictRoles{roles}
	f.schema.pending = []int{3}
	rel, err := f.svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)
	assert.Equal(t, []int{3}, rel.Changes.Applied)
	assert.NotEmpty(t, roles.granted)
	assert.Equal(t, rel.Number, runs(t, f.svc, "prod"))
}

// ownerChanges is a schema during whose migrations the owner is changed.
type ownerChanges struct {
	*fakeSchema
	change func()
}

func (o ownerChanges) ApplyIn(ctx context.Context, at appschema.Target, actor string, upTo int) (*appschema.Applied, error) {
	o.change()
	return o.fakeSchema.ApplyIn(ctx, at, actor, upTo)
}

func TestRelease_WithAContractLeavesTheRestOfTheRecord(t *testing.T) {
	f := schemaEnvFixture(t)
	f.svc.Schema = ownerChanges{fakeSchema: f.schema, change: func() { f.store.apps["app_shop"].OwnerEmail = "new@example.com" }}
	contract := 4
	_, err := f.svc.ReleaseWith(context.Background(), admin, "shop", ReleaseOptions{Contract: &contract})
	require.NoError(t, err)
	assert.Equal(t, "new@example.com", f.store.apps["app_shop"].OwnerEmail)
	assert.Equal(t, 4, f.store.apps["app_shop"].ContractVersion)
}
