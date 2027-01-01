package appsvc

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/approval/apprmoves"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// Of shop, jane is the owner and no administrator, and joe is neither (#3753).

// standing is what every environment of shop runs.
func standing(t *testing.T, svc *Service) []application.Environment {
	t.Helper()
	a, err := svc.Find(context.Background(), "shop")
	require.NoError(t, err)
	return a.Environments
}

// ownerFixture is shop with dev on a schema of its own and prod on orders,
// prod running release 1, and a queue of approvals.
func ownerFixture(t *testing.T) (schemaEnv, *fakeMoves) {
	t.Helper()
	fx := schemaEnvFixture(t)
	moves := &fakeMoves{approved: map[string]bool{}}
	fx.svc.MoveApprovals = moves
	_, err := fx.svc.AddEnvironment(context.Background(), jane, "shop", application.Environment{Name: "dev"}, "")
	require.NoError(t, err, "the owner puts an environment before the only one")
	return fx, moves
}

// The owner releases into the first environment with a migration and rolls it
// back, held to its schema, and the other environment stays as it was.
func TestOwner_HasTheFirstEnvironment(t *testing.T) {
	ctx := context.Background()
	fx, _ := ownerFixture(t)
	before := standing(t, fx.svc)
	require.Equal(t, 1, before[1].Release, "prod is pinned to what it ran")
	fx.schema.pending = []int{3}

	first, err := fx.svc.Release(ctx, jane, "shop", "photos")
	require.NoError(t, err)
	assert.Equal(t, jane.Email, first.CreatedBy)
	assert.Contains(t, fx.schema.calls, "apply orders_dev -1")
	assert.Equal(t, []int{3}, fx.schema.pending, "prod's schema does not have it")
	after := standing(t, fx.svc)
	assert.Equal(t, first.Number, after[0].Release)
	assert.Equal(t, before[1], after[1])

	second, err := fx.svc.Release(ctx, jane, "shop", "again")
	require.NoError(t, err)
	_, err = fx.svc.RollbackIn(ctx, jane, "shop", "dev", 0)
	require.NoError(t, err)
	assert.Equal(t, first.Number, standing(t, fx.svc)[0].Release, "back from %d", second.Number)
	assert.Contains(t, fx.schema.calls, "rollback orders_dev 3")
	assert.Equal(t, before[1], standing(t, fx.svc)[1])
	require.NotEmpty(t, fx.schema.confined)
	assert.NotContains(t, fx.schema.confined, false, "every step of the owner is held to the schema")

	_, err = fx.svc.Release(ctx, admin, "shop", "an administrator's")
	require.NoError(t, err)
	assert.False(t, fx.schema.confined[len(fx.schema.confined)-1])
}

// What the owner is refused changes nothing, and says what they may do.
func TestOwner_IsRefusedTheRest(t *testing.T) {
	ctx := context.Background()
	fx, _ := ownerFixture(t)
	_, err := fx.svc.Release(ctx, jane, "shop", "one")
	require.NoError(t, err)
	before := standing(t, fx.svc)
	calls := len(fx.schema.calls)
	run := jane
	run.Run = true
	for name, move := range map[string]func() error{
		"roll back prod":            func() error { _, err := fx.svc.RollbackIn(ctx, jane, "shop", "prod", 0); return err },
		"roll back the application": func() error { _, err := fx.svc.Rollback(ctx, jane, "shop", 0); return err },
		"another environment": func() error {
			_, err := fx.svc.AddEnvironment(ctx, jane, "shop", application.Environment{Name: "qa"}, "dev")
			return err
		},
		"one more before dev": func() error {
			_, err := fx.svc.AddEnvironment(ctx, jane, "shop", application.Environment{Name: "qa"}, "")
			return err
		},
		"remove dev":                  func() error { _, err := fx.svc.RemoveEnvironment(ctx, jane, "shop", "dev"); return err },
		"the rules of dev":            func() error { _, err := fx.svc.SetEnvironmentRules(ctx, jane, "shop", "dev", onlyPeople()); return err },
		"the rules of prod":           func() error { _, err := fx.svc.SetEnvironmentRules(ctx, jane, "shop", "prod", openToAll()); return err },
		"force":                       func() error { _, err := fx.svc.ReleaseWith(ctx, jane, "shop", ReleaseOptions{Force: true}); return err },
		"their automation releases":   func() error { _, err := fx.svc.Release(ctx, run, "shop", ""); return err },
		"their automation rolls back": func() error { _, err := fx.svc.RollbackIn(ctx, run, "shop", "dev", 0); return err },
		"their automation promotes":   func() error { _, err := fx.svc.Promote(ctx, run, "shop", "dev", 0); return err },
		"another application's owner": func() error { _, err := fx.svc.Release(ctx, joe, "shop", ""); return err },
		"their rollback":              func() error { _, err := fx.svc.RollbackIn(ctx, joe, "shop", "dev", 0); return err },
		"their promotion":             func() error { _, err := fx.svc.Promote(ctx, joe, "shop", "dev", 0); return err },
		"their environment": func() error {
			_, err := fx.svc.AddEnvironment(ctx, joe, "shop", application.Environment{Name: "qa"}, "")
			return err
		},
		"a promotion out of prod": func() error { _, err := fx.svc.Promote(ctx, joe, "shop", "prod", 0); return err },
	} {
		require.ErrorIs(t, move(), application.ErrNotAllowed, name)
	}
	assert.Equal(t, before, standing(t, fx.svc))
	assert.Len(t, fx.schema.calls, calls, "no migration ran")
	_, err = fx.svc.RollbackIn(ctx, jane, "shop", "prod", 0)
	assert.ErrorContains(t, err, "Its owner releases into dev and rolls it back, and asks an administrator to put a release into prod by promoting from dev")
}

// An application with one environment is an administrator's to release, as
// before, and the refusal says how its owner gets one of their own.
func TestOwner_WithOneEnvironment(t *testing.T) {
	ctx := context.Background()
	fx := schemaEnvFixture(t)
	_, err := fx.svc.Release(ctx, jane, "shop", "")
	require.ErrorIs(t, err, application.ErrNotAllowed)
	assert.ErrorContains(t, err, "Add an environment before it (manage_application command add_environment")
	assert.Empty(t, fx.store.releases["app_shop"])
	_, err = fx.svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)
	_, err = fx.svc.Rollback(ctx, jane, "shop", 0)
	require.ErrorIs(t, err, application.ErrNotAllowed)
	for _, e := range []application.Environment{{Name: "dev", WhoMayRelease: releasepolicy.People}, {Name: "dev", ReleasedOnly: true}} {
		_, err = fx.svc.AddEnvironment(ctx, jane, "shop", e, "")
		require.ErrorIs(t, err, application.ErrNotAllowed, "the rules are an administrator's")
	}
}

// While dev runs in prod's schema, a migration of dev is one of prod.
func TestOwner_RefusedInASharedSchema(t *testing.T) {
	ctx := context.Background()
	fx, _ := ownerFixture(t)
	fx.store.apps["app_shop"].Environments[0].Schema = ""
	_, err := fx.svc.Release(ctx, jane, "shop", "")
	require.ErrorIs(t, err, application.ErrNotAllowed)
	assert.ErrorContains(t, err, "dev of application \"shop\" runs in schema orders, which prod runs in too")
	assert.NotContains(t, fx.schema.calls, "apply orders -1")
	_, err = fx.svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)
}

// A release and a rollback move the sites calling dev only where the owner may
// move them on the site itself, and it is asked before anything changes.
func TestOwner_MovesOnlyTheSitesTheyManage(t *testing.T) {
	ctx := context.Background()
	svc, sites := siteEnvFixture(t)
	first, err := svc.Release(ctx, jane, "shop", "")
	require.NoError(t, err)
	assert.Equal(t, []pinCall{{jane.Email, "shop-web", "dev", 5}}, sites.pins)
	sites.latest, sites.releases[6] = 6, true
	second, err := svc.Release(ctx, jane, "shop", "")
	require.NoError(t, err)

	sites.mayPin = map[string]error{"shop-web/dev 7": errors.New("not yours"), "shop-web/dev 5": errors.New("not yours")}
	sites.latest, sites.releases[7], sites.pins = 7, true, nil
	_, err = svc.Release(ctx, jane, "shop", "")
	require.ErrorContains(t, err, "site part shop-web/dev would move to release 7: not yours")
	_, err = svc.RollbackIn(ctx, jane, "shop", "dev", first.Number)
	require.ErrorContains(t, err, "site part shop-web/dev would move to release 5: not yours")
	assert.Empty(t, sites.pins)
	assert.Equal(t, second.Number, standing(t, svc)[0].Release)
	_, err = svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err, "an administrator is not asked")
}

// approve lets the queue answer that an administrator approved the move the
// error waits for.
func approve(t *testing.T, svc *Service, moves *fakeMoves, by application.Actor, err error) Move {
	t.Helper()
	m := waitingMove(t, err)
	_, ferr := svc.RequestMove(context.Background(), by, m, "for Monday")
	require.NoError(t, ferr)
	moves.approved[m.Stamp] = true
	return m
}

// The owner's promotion is a request until an administrator approved exactly
// it. prod is the next environment and the last one here.
func TestOwner_PromotesWhatWasApproved(t *testing.T) {
	ctx := context.Background()
	fx, moves := ownerFixture(t)
	fx.schema.pending = []int{3}
	rel, err := fx.svc.Release(ctx, jane, "shop", "photos")
	require.NoError(t, err)
	before := standing(t, fx.svc)

	_, err = fx.svc.Promote(ctx, jane, "shop", "dev", rel.Number)
	m := waitingMove(t, err)
	assert.True(t, m.ForAdministrator())
	assert.Equal(t, before, standing(t, fx.svc), "nothing moved before it is approved")
	assert.Equal(t, "The owner of the application asks to promote release 2 of application shop from dev to prod, which runs release 1 now."+
		" Its schema holds migrations up to version 3, applied in prod first.", m.Question())
	self := jane
	self.Decided, self.Agent = m.Key(), true
	_, err = fx.svc.Promote(ctx, self, "shop", "dev", rel.Number)
	assert.Contains(t, waitingMove(t, err).Question(), "An agent asks to promote release 2", "a yes in the owner's own client decides nothing")

	approve(t, fx.svc, moves, jane, err)
	out, err := fx.svc.Promote(ctx, jane, "shop", "dev", rel.Number)
	require.NoError(t, err)
	assert.Equal(t, Promoted{From: "dev", To: "prod", Release: 2, Replaced: 1, Applied: []int{3}, DecidedBy: DecidedByApproval}, *out)
	assert.Equal(t, rel.Number, standing(t, fx.svc)[1].Release)
	assert.Equal(t, []string{"of " + m.Stamp}, moves.used)
	assert.Equal(t, []string{jane.Email + " prod 2"}, moves.settled)
	assert.False(t, fx.schema.confined[len(fx.schema.confined)-1], "what an administrator approved runs as theirs")
	assert.Equal(t, []string{"", " to 3"}, fx.schema.approved, "and only with the text they approved")

	_, err = fx.svc.Promote(ctx, jane, "shop", "dev", rel.Number)
	require.ErrorContains(t, err, "prod already runs release 2")
	var waits *MoveWaitingError
	assert.NotErrorAs(t, err, &waits, "nobody is asked about a move of nothing")
}

// An approval is for one release: once dev runs another, the approved one can
// still be promoted, by its number, and the newer one cannot.
func TestOwner_ApprovedReleaseIsNotTheNewerOne(t *testing.T) {
	ctx := context.Background()
	fx, moves := ownerFixture(t)
	two, err := fx.svc.Release(ctx, jane, "shop", "two")
	require.NoError(t, err)
	_, err = fx.svc.Promote(ctx, jane, "shop", "dev", two.Number)
	approve(t, fx.svc, moves, jane, err)
	find := func() *application.Application {
		a, err := fx.svc.Find(ctx, "shop")
		require.NoError(t, err)
		return a
	}
	require.NotNil(t, fx.svc.ApprovedPromotion(ctx, jane, find(), "prod"))

	three, err := fx.svc.Release(ctx, jane, "shop", "three")
	require.NoError(t, err)
	ok := fx.svc.ApprovedPromotion(ctx, jane, find(), "prod")
	require.NotNil(t, ok)
	assert.Equal(t, two.Number, ok.Release, "the page names the release that was approved")
	assert.Nil(t, fx.svc.ApprovedPromotion(ctx, joe, find(), "prod"))
	assert.Nil(t, fx.svc.ApprovedPromotion(ctx, admin, find(), "prod"), "an administrator needs none")
	assert.Nil(t, fx.svc.ApprovedPromotion(ctx, jane, find(), "dev"))

	_, err = fx.svc.Promote(ctx, jane, "shop", "dev", three.Number)
	assert.Equal(t, three.Number, waitingMove(t, err).Release)
	_, err = fx.svc.Promote(ctx, jane, "shop", "dev", 0)
	assert.Equal(t, three.Number, waitingMove(t, err).Release, "without a number it is the one dev runs")
	assert.Equal(t, 1, runs(t, fx.svc, "prod"))
	_, err = fx.svc.Promote(ctx, jane, "shop", "dev", 1)
	require.ErrorAs(t, err, new(*basedon.NewerError), "nobody approved release 1")

	out, err := fx.svc.Promote(ctx, jane, "shop", "dev", two.Number)
	require.NoError(t, err)
	assert.Equal(t, two.Number, out.Release)
	assert.Equal(t, two.Number, runs(t, fx.svc, "prod"))
	assert.Nil(t, fx.svc.ApprovedPromotion(ctx, jane, find(), "prod"), "it is used")

	_, err = fx.svc.Promote(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err)
	_, err = fx.svc.Promote(ctx, jane, "shop", "dev", two.Number)
	require.ErrorAs(t, err, new(*basedon.NewerError), "an approval that was used lets nothing through")
	assert.Equal(t, three.Number, runs(t, fx.svc, "prod"))
}

// What an administrator read is what goes: another migration text, another
// release in prod, or an approval that somebody else used needs a new one.
func TestOwner_AnApprovalLapses(t *testing.T) {
	for name, change := range map[string]func(*testing.T, schemaEnv, *fakeMoves) error{
		"the text of a migration": func(_ *testing.T, fx schemaEnv, _ *fakeMoves) error {
			fx.schema.text = "other"
			return application.ErrApprovalRequired
		},
		"the rules of prod": func(_ *testing.T, fx schemaEnv, _ *fakeMoves) error {
			e := &fx.store.apps["app_shop"].Environments[1]
			e.UpdatedAt = e.UpdatedAt.AddDate(0, 0, 1)
			return application.ErrApprovalRequired
		},
		"a rejected request": func(_ *testing.T, _ schemaEnv, moves *fakeMoves) error {
			clear(moves.approved)
			return application.ErrApprovalRequired
		},
		"a second click": func(_ *testing.T, _ schemaEnv, moves *fakeMoves) error {
			moves.useErr = apprmoves.ErrUsed
			return apprmoves.ErrUsed
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			fx, moves := ownerFixture(t)
			_, err := fx.svc.Release(ctx, jane, "shop", "")
			require.NoError(t, err)
			_, err = fx.svc.Promote(ctx, jane, "shop", "dev", 0)
			approve(t, fx.svc, moves, jane, err)
			want := change(t, fx, moves)
			_, err = fx.svc.Promote(ctx, jane, "shop", "dev", 0)
			require.ErrorIs(t, err, want)
			assert.Equal(t, 1, runs(t, fx.svc, "prod"))
			assert.Empty(t, moves.settled)
		})
	}
}

// The sites that go with a promotion are part of what is approved.
func TestOwner_ApprovalNamesTheSites(t *testing.T) {
	ctx := context.Background()
	svc, sites := siteEnvFixture(t)
	moves := &fakeMoves{approved: map[string]bool{}}
	svc.MoveApprovals = moves
	_, err := svc.Release(ctx, jane, "shop", "")
	require.NoError(t, err)
	_, err = svc.Promote(ctx, jane, "shop", "dev", 0)
	m := approve(t, svc, moves, jane, err)
	assert.Contains(t, m.Question(), "It moves site shop-web/prod to its release 5.")
	sites.pins = nil
	sites.mayPin = map[string]error{"shop-web/prod 5": errors.New("not yours")}
	_, err = svc.Promote(ctx, jane, "shop", "dev", 0)
	require.NoError(t, err, "the administrator approved the site with it")
	assert.Equal(t, []pinCall{{jane.Email, "shop-web", "prod", 5}}, sites.pins)
}

// With three environments the owner asks for the second alone.
func TestOwner_AsksForTheSecondOfThree(t *testing.T) {
	ctx := context.Background()
	fx, _ := ownerFixture(t)
	_, err := fx.svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "stage"}, "dev")
	require.NoError(t, err)
	_, err = fx.svc.Release(ctx, jane, "shop", "")
	require.NoError(t, err)
	_, err = fx.svc.Promote(ctx, jane, "shop", "dev", 0)
	assert.Equal(t, "stage", waitingMove(t, err).Environment)
	_, err = fx.svc.Promote(ctx, jane, "shop", "stage", 0)
	require.ErrorIs(t, err, application.ErrNotAllowed)
	assert.ErrorContains(t, err, "environment prod of application \"shop\" is for administrators")
}

// A deployment that keeps no requests has nothing an administrator could
// approve.
func TestOwner_WithoutApprovals(t *testing.T) {
	ctx := context.Background()
	fx, _ := ownerFixture(t)
	fx.svc.MoveApprovals = nil
	_, err := fx.svc.Release(ctx, jane, "shop", "")
	require.NoError(t, err)
	_, err = fx.svc.Promote(ctx, jane, "shop", "dev", 0)
	require.ErrorIs(t, err, application.ErrNotAllowed)
	assert.ErrorContains(t, err, "keeps no requests")
	a, err := fx.svc.Find(ctx, "shop")
	require.NoError(t, err)
	assert.Nil(t, fx.svc.ApprovedPromotion(ctx, jane, a, "prod"))
}
