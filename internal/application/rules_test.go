package application

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// isRefused asserts that err is a refusal whose sentence says what it should.
func isRefused(t *testing.T, err error, says string) {
	t.Helper()
	var refusal *RefusedError
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, refusal.Msg, says)
}

// threeStages is an application whose dev has a schema of its own, and whose
// stage and prod share the application's.
func threeStages() *Application {
	return &Application{
		ID: "app_1", Name: "shop", Schema: "shop", CurrentRelease: 9,
		Environments: []Environment{{Name: "dev", Release: 9, Schema: "shop_dev"}, {Name: "stage", Release: 7}, {Name: "prod", Release: 7}},
		Parts: []Part{
			{Kind: KindScript, ID: "s1"},
			{Kind: KindSite, ID: "web/prod", ReleaseMode: ModeLinked},
			{Kind: KindSite, ID: "help/prod", ReleaseMode: ModeCoupled},
		},
	}
}

func TestSchemasOfEnvironments(t *testing.T) {
	a := threeStages()
	assert.Equal(t, "shop_dev", EnvironmentSchema(a, &a.Environments[0]))
	assert.Equal(t, "shop", EnvironmentSchema(a, &a.Environments[1]))
	assert.Equal(t, "shop", EnvironmentSchema(a, nil))

	assert.True(t, Exclusive(a, 0), "a rollback of dev may revert the migrations of dev's own schema")
	assert.False(t, Exclusive(a, 2), "and one of prod may not: stage uses the same tables")
	assert.False(t, Exclusive(a, -1))
	assert.True(t, Exclusive(&Application{}, -1))

	assert.Equal(t, "stage", UsedBy(a, "shop"))
	assert.Empty(t, UsedBy(a, "billing"))
	assert.Equal(t, []string{"prod"}, Sharers(a, 1))
	assert.Empty(t, Sharers(a, 0))
	sharing := Sharing(a)
	require.Len(t, sharing, 1, "the last environment is the schema's own")
	assert.Equal(t, "stage", sharing[0].Name)
}

func TestLandingAndNames(t *testing.T) {
	a := threeStages()
	env, running := Landing(a)
	assert.Equal(t, "dev", env)
	assert.Equal(t, 9, running)
	assert.Equal(t, "prod", LastName(a))
	assert.Equal(t, "dev, stage, prod", EnvironmentNames(a))
	assert.True(t, LastOrOnly(a, "prod"))
	assert.True(t, LastOrOnly(a, ""))
	assert.False(t, LastOrOnly(a, "stage"))

	none := &Application{CurrentRelease: 4}
	env, running = Landing(none)
	assert.Empty(t, env)
	assert.Equal(t, 4, running)
	assert.Empty(t, LastName(none))
	assert.Equal(t, "none", EnvironmentNames(none))
	assert.True(t, LastOrOnly(none, "prod"))
}

func TestPromotion(t *testing.T) {
	a := threeStages()
	src, dst, err := Promotion(a, "dev")
	require.NoError(t, err)
	assert.Equal(t, "dev", src.Name)
	assert.Equal(t, "stage", dst.Name)

	src, dst, err = Promotion(a, "stage")
	require.NoError(t, err, "promoting what runs already finishes what was left")
	assert.Equal(t, src.Release, dst.Release)
	_, _, err = Promotion(a, "prod")
	isRefused(t, err, "nothing to promote it to")
	_, _, err = Promotion(a, "test")
	isRefused(t, err, "it has dev, stage, prod")
	a.Environments[0].Release = 0
	_, _, err = Promotion(a, "dev")
	isRefused(t, err, "dev runs no release yet")
	_, err = NextEnvironment(a, "test")
	isRefused(t, err, `no environment "test"`)
}

func TestRollbackPlace(t *testing.T) {
	a := threeStages()
	ctx := t.Context()
	restored := map[int]int{}
	read := func(_ context.Context, id string, n int) (*Release, error) {
		assert.Equal(t, "app_1", id)
		return &Release{Number: n, Restored: restored[n]}, nil
	}
	e, to, err := RollbackPlace(ctx, a, "", 0, read)
	require.NoError(t, err)
	assert.Equal(t, "prod", e.Name, "no name is the last environment")
	assert.Equal(t, 6, to, "no release is the one before")
	restored[7], restored[4] = 4, 2
	_, to, err = RollbackPlace(ctx, a, "", 0, read)
	require.NoError(t, err)
	assert.Equal(t, 1, to, "a rollback runs what it restored, so the one before is the one before that")
	_, _, err = RollbackPlace(ctx, a, "", 0, func(context.Context, string, int) (*Release, error) { return nil, ErrNoRelease })
	require.ErrorIs(t, err, ErrNoRelease)
	_, to, err = RollbackPlace(ctx, a, "dev", 3, read)
	require.NoError(t, err)
	assert.Equal(t, 3, to)

	_, _, err = RollbackPlace(ctx, a, "prod", 7, read)
	isRefused(t, err, "prod runs release 7 already")
	for _, bad := range []int{8, -1} {
		_, _, err = RollbackPlace(ctx, a, "prod", bad, read)
		isRefused(t, err, "no earlier release")
	}
	a.Environments[2].Release = 1
	_, _, err = RollbackPlace(ctx, a, "prod", 0, read)
	isRefused(t, err, "it runs release 1")
	_, _, err = RollbackPlace(ctx, a, "test", 1, read)
	isRefused(t, err, `no environment "test"`)
}

func TestCheckRules(t *testing.T) {
	require.NoError(t, CheckRules(EnvironmentRules{WhoMayRelease: new(releasepolicy.People)}))
	require.NoError(t, CheckRules(EnvironmentRules{ReleasedOnly: new(false)}))
	require.NoError(t, CheckRules(EnvironmentRules{OwnSchema: new(true)}))
	isRefused(t, CheckRules(EnvironmentRules{}), "who_may_release")
	isRefused(t, CheckRules(EnvironmentRules{OwnSchema: new(false)}), "never back onto a shared one")
	isRefused(t, CheckRules(EnvironmentRules{WhoMayRelease: new("friends")}), "friends")
}

func TestCheckEnvironments(t *testing.T) {
	envs := []Environment{{Name: "dev", Release: 5}, {Name: "prod", WhoMayRelease: releasepolicy.People}}
	require.NoError(t, CheckEnvironments(envs))
	assert.Zero(t, envs[0].Release, "a new application runs nothing yet, whatever was sent")

	isRefused(t, CheckEnvironments([]Environment{{Name: "dev"}, {Name: "prod"}, {Name: "dev"}}), "environment 3 is the same as environment 1")
	isRefused(t, CheckEnvironments([]Environment{{Name: "Prod"}}), "a lowercase letter")
	isRefused(t, CheckEnvironments([]Environment{{Name: "prod", WhoMayRelease: "friends"}}), "friends")
	isRefused(t, CheckEnvironments(make([]Environment, MaxEnvironments+1)), "at most 10")
}

func TestSiteCalls(t *testing.T) {
	a := threeStages()
	require.NoError(t, SiteCalls(a, "web/prod"))
	require.NoError(t, SiteCalls(&Application{}, "web/test"))
	require.NoError(t, SiteCalls(a, "not-a-site-part"))
	isRefused(t, SiteCalls(a, "web/test"), "add environment test first")
}

func TestWhichSitesARelaseMoves(t *testing.T) {
	a := threeStages()
	named, err := Moving(a, []string{"web/prod"})
	require.NoError(t, err)
	assert.Empty(t, Unmoved(a, named))
	assert.Equal(t, map[string]bool{"web/prod": true}, Unmoved(a, nil), "a linked site stays unless the release names it")
	_, err = Moving(a, []string{"s1"})
	isRefused(t, err, "not a site part of shop")

	pins := []Pin{{Kind: KindScript, PartID: "web/prod"}, {Kind: KindSite, PartID: "web/prod"}, {Kind: KindSite, PartID: "help/prod"}}
	assert.Equal(t, []Pin{pins[0], pins[2]}, WithoutSites(pins, Unmoved(a, nil)), "only the site part is left out, not a script of that id")
}

// A rollback takes a coupled site to the target's release and a linked one
// back to what it served before the release that moved it.
func TestRollbackSitePins(t *testing.T) {
	a := threeStages()
	script := Pin{Kind: KindScript, PartID: "s1", Version: 2}
	coupled := Pin{Kind: KindSite, PartID: "help/prod", Version: 11}
	target := &Release{Pins: []Pin{script, coupled, {Kind: KindSite, PartID: "web/prod", Version: 3}}}
	current := &Release{Changes: Changes{Parts: []PinChange{
		{Kind: KindSite, PartID: "web/prod", From: 20, To: 22}, {Kind: KindSite, PartID: "help/prod", From: 11, To: 12},
	}}}
	assert.Equal(t, []Pin{script, coupled, {Kind: KindSite, PartID: "web/prod", Version: 20}}, RollbackSitePins(a, current, target))
	assert.Equal(t, []Pin{script, coupled}, RollbackSitePins(a, &Release{}, target), "one the release left alone stays where the site put it")
}

func TestPartMode(t *testing.T) {
	for _, c := range []struct{ kind, mode, want string }{
		{KindSite, "", ModeLinked}, {KindSite, " coupled ", ModeCoupled}, {KindScript, "", ""},
	} {
		got, err := PartMode(c.kind, c.mode)
		require.NoError(t, err)
		assert.Equal(t, c.want, got)
	}
	for _, c := range []struct{ kind, mode, says string }{
		{"table", "", "one of script"}, {KindScript, ModeCoupled, "a script part has none"}, {KindSite, "tied", "linked or coupled"},
	} {
		_, err := PartMode(c.kind, c.mode)
		isRefused(t, err, c.says)
	}
	assert.Equal(t, "web/dev", CurrentSitePart(KindSite, "web/default"))
	assert.Equal(t, "web/default", CurrentSitePart(KindScript, "web/default"))
	assert.Equal(t, "web/prod", CurrentSitePart(KindSite, "web/prod"))
}

func TestCheckContractAndNormalize(t *testing.T) {
	require.NoError(t, CheckContract(0))
	require.NoError(t, CheckContract(MaxContract))
	isRefused(t, CheckContract(-1), "whole number")
	isRefused(t, CheckContract(MaxContract+1), "whole number")

	c := Changes{Applied: []int{3}}
	c.Normalize()
	assert.Equal(t, Changes{Parts: []PinChange{}, Applied: []int{3}, Reverted: []int{}}, c, "a reader gets lists, never null")
}

// A release refused for its sites is a refusal to every caller that knows
// only those.
func TestSiteRefusedError(t *testing.T) {
	isRefused(t, &SiteRefusedError{Msg: "web/prod works with contract 2", Code: SiteContract}, "works with contract 2")
}

func TestSteps(t *testing.T) {
	Enter(context.Background(), StepChecking, 0, 0) // nobody follows it
	var told []Step
	ctx := WithSteps(context.Background(), func(s Step) { told = append(told, s) })
	Enter(ctx, StepChecking, 0, 0)
	Enter(ctx, StepMigrations, 2, 5)
	assert.Equal(t, []Step{{Name: StepChecking}, {Name: StepMigrations, Done: 2, Of: 5}}, told)
}

// A version changes with what a page saves, and with nothing else.
func TestVersions(t *testing.T) {
	a := threeStages()
	v := RecordVersion(a)
	require.Len(t, v, versionLength)
	a.CurrentRelease++
	assert.Equal(t, v, RecordVersion(a), "a release is not a change of the record")
	a.OwnerEmail = "dana@example.com"
	assert.NotEqual(t, v, RecordVersion(a))

	e := &a.Environments[0]
	rules := RulesVersion(e)
	e.Release++
	assert.Equal(t, rules, RulesVersion(e))
	e.ReleasedOnly = true
	assert.NotEqual(t, rules, RulesVersion(e))

	assert.Equal(t, SecretConnectionsVersion(nil), SecretConnectionsVersion([]string{}))
	assert.NotEqual(t, SecretConnectionsVersion(nil), SecretConnectionsVersion([]string{"erp"}))
	assert.Empty(t, VersionOf(func() {}))

	vars := []Variable{{Name: "KEY", Value: "a"}, {Name: "KEY", Environment: "prod", Value: "b"}, {Name: "OTHER", Value: "c"}}
	key := VariableVersion(vars, "KEY")
	assert.Equal(t, key, VariableVersion([]Variable{vars[1], vars[0]}, "KEY"), "neither the order nor another variable counts")
	vars[1].Value = "z"
	assert.NotEqual(t, key, VariableVersion(vars, "KEY"))
	assert.Equal(t, VariableVersion(nil, "NEW"), VariableVersion(vars, "NEW"))
}

func TestWhatWasNotRecorded(t *testing.T) {
	broken := errors.New("connection lost")
	assert.Equal(t, broken, Unrecorded(broken, nil, "were applied"))
	err := Unrecorded(broken, []int{4, 5}, "were applied")
	require.ErrorIs(t, err, broken)
	assert.Contains(t, err.Error(), "migrations [4 5] were applied")

	late := Looked("dev", 7, Release{Number: 8, CreatedBy: "sam@example.com"})
	var newer *basedon.NewerError
	require.ErrorAs(t, late, &newer)
	assert.Equal(t, 8, newer.Current)
	assert.Contains(t, Unrecorded(late, []int{4}, "were applied").Error(), "were applied, and that stays")
	require.NoError(t, Looked("dev", 8, Release{Number: 8}))
	require.NoError(t, Looked("dev", 0, Release{Number: 8}), "a caller that did not say what it looked at")
}

func TestNextWrite(t *testing.T) {
	ctx := basedon.With(context.Background(), "v1")
	_, sent := basedon.Version(ctx)
	require.True(t, sent)
	_, sent = basedon.Version(NextWrite(ctx))
	assert.False(t, sent, "the second write of a request does not compare with what the first replaced")
}
