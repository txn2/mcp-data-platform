package appsvc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appgate"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// recordIn records a release into one environment of an application with
// several, holding its pins only in the last.
func (m *memStore) recordIn(id string, r application.Recorded) (*application.Release, error) {
	a := m.apps[id]
	e, i, ok := a.EnvironmentNamed(r.Environment)
	if !ok {
		return nil, application.ErrNotFound
	}
	if e.Release != r.After {
		return nil, application.ErrStale
	}
	rel := r.Release
	rel.Number = len(m.releases[id]) + 1
	m.releases[id] = append(m.releases[id], rel)
	m.runIn(a, i, rel.Number)
	return &rel, nil
}

func (m *memStore) runIn(a *application.Application, i, number int) {
	a.Environments[i].Release = number
	a.Environments[i].UpdatedAt = a.Environments[i].UpdatedAt.Add(time.Second)
	if i == len(a.Environments)-1 {
		a.CurrentRelease = number
		for _, r := range m.releases[a.ID] {
			if r.Number == number {
				for _, p := range r.Pins {
					m.held[p.Kind+"/"+p.PartID] = p.Version
				}
			}
		}
	}
}

func (m *memStore) AddEnvironment(ctx context.Context, id string, e application.Environment, after string) error {
	if e.FirstPin != nil {
		// The real store records the first pin in the add's transaction: a
		// pin that fails adds nothing.
		if _, err := m.Record(ctx, id, *e.FirstPin); err != nil {
			return fmt.Errorf("nothing was added: pinning what %s runs: %w", e.FirstPin.Environment, err)
		}
		e.FirstPin = nil
	}
	a := m.apps[id]
	at := 0
	if after != "" {
		_, i, _ := a.EnvironmentNamed(after)
		at = i + 1
	}
	if _, _, ok := a.EnvironmentNamed(e.Name); ok && e.Name != "" {
		return application.ErrNameTaken
	}
	if e.Held != nil {
		m.runRoles[id+"/"+e.Held.Schema] = application.RunRole{
			ApplicationID: id, Connection: e.Held.Connection, Schema: e.Held.Schema, Role: e.Held.Role, SealedPassword: e.Held.SealedPassword,
		}
	}
	e.Held = nil
	a.Environments = slices.Insert(a.Environments, at, e)
	return nil
}

func (m *memStore) RemoveEnvironment(_ context.Context, id, name string) error {
	a := m.apps[id]
	a.Environments = slices.DeleteFunc(a.Environments, func(e application.Environment) bool { return e.Name == name })
	return nil
}

func (m *memStore) SetEnvironmentRelease(_ context.Context, id string, mv application.Move) error {
	a := m.apps[id]
	e, i, _ := a.EnvironmentNamed(mv.Environment)
	if e.Release != mv.Expect {
		return application.ErrStale
	}
	if mv.Spend != nil { // in the transaction of the move
		if err := mv.Spend(context.Background(), nil); err != nil {
			return err
		}
	}
	m.runIn(a, i, mv.Number)
	delete(m.back, id+"/"+e.Name)
	if mv.Action == application.MoveRollback {
		m.back[id+"/"+e.Name] = mv.Number
	}
	return nil
}

func (m *memStore) LastRollback(_ context.Context, id, name string) (int, error) {
	return m.back[id+"/"+name], nil
}

func (m *memStore) SetEnvironmentRules(_ context.Context, id, name string, r application.EnvironmentRules, _ string) error {
	e, _, _ := m.apps[id].EnvironmentNamed(name)
	if r.WhoMayRelease != nil {
		e.WhoMayRelease = *r.WhoMayRelease
	}
	if r.ReleasedOnly != nil {
		e.ReleasedOnly = *r.ReleasedOnly
	}
	return nil
}

func (m *memStore) SetEnvironmentSchema(_ context.Context, id, name string, held application.HeldSchema, _ string) error {
	e, _, ok := m.apps[id].EnvironmentNamed(name)
	if !ok {
		return application.ErrNotFound
	}
	if m.failEnvSchema != nil {
		return m.failEnvSchema
	}
	e.Schema = held.Schema
	m.runRoles[id+"/"+held.Schema] = application.RunRole{
		ApplicationID: id, Connection: held.Connection, Schema: held.Schema, Role: held.Role, SealedPassword: held.SealedPassword,
	}
	return nil
}

func (m *memStore) Variables(_ context.Context, id string) ([]application.Variable, error) {
	return slices.Clone(m.vars[id]), nil
}

func (m *memStore) SaveVariable(_ context.Context, id string, c application.VariableChange) error {
	m.vars[id] = slices.DeleteFunc(m.vars[id], func(v application.Variable) bool {
		_, set := c.Set[v.Environment]
		return v.Name == c.Name && (set || slices.Contains(c.Remove, v.Environment))
	})
	for env, value := range c.Set {
		m.vars[id] = append(m.vars[id], application.Variable{Environment: env, Name: c.Name, Value: value, UpdatedBy: c.By})
	}
	return nil
}

// envFixture is an application with dev and prod holding scriptA.
func envFixture(t *testing.T) (*Service, *memStore) {
	t.Helper()
	svc, store, _, _, _ := fixture()
	store.vars = map[string][]application.Variable{}
	svc.Environments = store
	a, err := svc.Create(context.Background(), jane, application.Application{
		Name: "shop", Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}},
	})
	require.NoError(t, err)
	_, err = svc.AddPart(context.Background(), jane, a.ID, application.KindScript, scriptA)
	require.NoError(t, err)
	return svc, store
}

// A release lands in dev; promote moves it to prod, which then holds it; a
// rollback moves one environment back (#2696).
func TestReleasePromoteRollbackPerEnvironment(t *testing.T) {
	ctx := context.Background()
	svc, store := envFixture(t)

	rel, err := svc.Release(ctx, admin, "shop", "first")
	require.NoError(t, err)
	a, _ := svc.Find(ctx, "shop")
	assert.Equal(t, rel.Number, a.Environments[0].Release)
	assert.Equal(t, 0, a.CurrentRelease, "dev's release is not live")
	assert.Zero(t, store.held["script/"+scriptA])

	_, err = svc.Promote(ctx, jane, "shop", "dev", 0)
	require.ErrorIs(t, err, application.ErrNotAllowed)
	_, err = svc.Promote(ctx, admin, "shop", "prod", 0)
	require.ErrorContains(t, err, "last environment")
	_, err = svc.Promote(ctx, admin, "shop", "qa", 0)
	require.ErrorContains(t, err, `no environment "qa"`)
	_, err = svc.Promote(ctx, admin, "shop", "dev", rel.Number+1)
	newer, ok := errors.AsType[*basedon.NewerError](err)
	require.True(t, ok, "what was looked at is not what dev runs (#3584): %v", err)
	assert.Equal(t, []int{rel.Number + 1, rel.Number}, []int{newer.Asked, newer.Current})
	p, err := svc.Promote(ctx, admin, "shop", "dev", rel.Number)
	require.NoError(t, err)
	assert.Equal(t, Promoted{From: "dev", To: "prod", Release: rel.Number, Applied: []int{}}, *p)
	p, err = svc.Promote(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err, "promoting it again moves nothing (#3584)")
	assert.Equal(t, rel.Number, p.Replaced)
	a, _ = svc.Find(ctx, "shop")
	assert.Equal(t, rel.Number, a.CurrentRelease)
	assert.Equal(t, 1, store.held["script/"+scriptA])

	second, err := svc.Release(ctx, admin, "shop", "second")
	require.NoError(t, err)
	_, err = svc.RollbackIn(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err)
	a, _ = svc.Find(ctx, "shop")
	assert.Equal(t, rel.Number, a.Environments[0].Release, "dev back to the release before %d", second.Number)
	_, err = svc.RollbackShown(ctx, admin, "shop", "dev", application.Back{Running: rel.Number})
	require.ErrorContains(t, err, "no earlier release")
	_, err = svc.RollbackIn(ctx, jane, "shop", "prod", 0)
	require.ErrorIs(t, err, application.ErrNotAllowed)
}

func TestEnvironmentsAreAdministrators(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)

	_, err := svc.AddEnvironment(ctx, jane, "shop", application.Environment{Name: "stage"}, "dev")
	require.ErrorIs(t, err, application.ErrNotAllowed)
	_, err = svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "Stage!"}, "dev")
	require.ErrorContains(t, err, "lowercase")
	_, err = svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "stage"}, "prod")
	require.ErrorContains(t, err, "add the new one before it")
	_, err = svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "stage"}, "qa")
	require.ErrorContains(t, err, `no environment "qa"`)
	a, err := svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "stage", WhoMayRelease: releasepolicy.People}, "dev")
	require.NoError(t, err)
	assert.Equal(t, "stage", a.Environments[1].Name)
	_, err = svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "stage"}, "dev")
	require.ErrorContains(t, err, "already has")

	a, err = svc.SetEnvironmentRules(ctx, admin, "shop", "stage", openToAll())
	require.NoError(t, err)
	assert.Equal(t, releasepolicy.Anyone, a.Environments[1].WhoMayRelease)
	_, err = svc.SetEnvironmentRules(ctx, jane, "shop", "stage", onlyPeople())
	require.ErrorIs(t, err, application.ErrNotAllowed)

	_, err = svc.RemoveEnvironment(ctx, admin, "shop", "prod")
	require.ErrorContains(t, err, "cannot be removed")
	_, err = svc.RemoveEnvironment(ctx, jane, "shop", "stage")
	require.ErrorIs(t, err, application.ErrNotAllowed)
	a, err = svc.RemoveEnvironment(ctx, admin, "shop", "stage")
	require.NoError(t, err)
	assert.Len(t, a.Environments, 2)

	_, err = svc.Create(ctx, jane, application.Application{Name: "twice", Environments: []application.Environment{{Name: "dev"}, {Name: "dev"}}})
	require.ErrorContains(t, err, "environment 2 is the same as environment 1")
	_, err = svc.Create(ctx, jane, application.Application{Name: "bad", Environments: []application.Environment{{Name: "Dev"}}})
	require.ErrorContains(t, err, "lowercase")
}

func TestVariablesAreTheOwnersAndAdministrators(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)

	require.NoError(t, svc.SetVariable(ctx, jane, "shop", application.Variable{Name: "API_BASE", Value: "https://x.example.com"}))
	require.NoError(t, svc.SetVariable(ctx, admin, "shop", application.Variable{Environment: "prod", Name: "API_BASE", Value: "https://y.example.com"}))
	require.ErrorIs(t, svc.SetVariable(ctx, joe, "shop", application.Variable{Name: "API_BASE", Value: "z"}), application.ErrNotAllowed)
	require.ErrorContains(t, svc.SetVariable(ctx, jane, "shop", application.Variable{Name: "lower", Value: "v"}), "uppercase")
	require.ErrorContains(t, svc.SetVariable(ctx, jane, "shop", application.Variable{Environment: "qa", Name: "A", Value: "v"}), `no environment "qa"`)
	vars, err := svc.Variables(ctx, jane, "shop")
	require.NoError(t, err)
	assert.Len(t, vars, 2)
	assert.Equal(t, map[string]string{"API_BASE": "https://y.example.com"}, application.VariablesFor(vars, "prod"))
	assert.Equal(t, map[string]string{"API_BASE": "https://x.example.com"}, application.VariablesFor(vars, "dev"))
	_, err = svc.Variables(ctx, joe, "shop")
	require.ErrorIs(t, err, application.ErrNotAllowed)
	require.NoError(t, svc.DeleteVariable(ctx, jane, "shop", "prod", "API_BASE"))
	vars, _ = svc.Variables(ctx, jane, "shop")
	assert.Len(t, vars, 1)
}

func TestEnvironmentsNeedAStore(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _ := fixture()
	_, err := svc.Create(ctx, jane, application.Application{Name: "shop"})
	require.NoError(t, err)
	_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
	require.ErrorIs(t, err, errNoEnvironments)
	_, err = svc.Variables(ctx, jane, "shop")
	require.ErrorIs(t, err, errNoEnvironments)
}

// The refusals each environment operation names (#2696).
func TestEnvironmentRefusals(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)
	_, err := svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)

	_, err = svc.RollbackIn(ctx, admin, "shop", "qa", 0)
	require.ErrorContains(t, err, `no environment "qa"`)
	_, err = svc.RollbackIn(ctx, admin, "shop", "dev", 5)
	require.ErrorContains(t, err, "no earlier release")
	_, err = svc.RollbackIn(ctx, admin, "shop", "prod", 0)
	require.ErrorContains(t, err, "no earlier release", "the last environment is the application's rollback")
	_, err = svc.RollbackIn(ctx, admin, "nope", "dev", 0)
	require.ErrorIs(t, err, application.ErrNotFound)

	_, err = svc.RemoveEnvironment(ctx, admin, "shop", "qa")
	require.ErrorContains(t, err, `no environment "qa"`)
	_, err = svc.RemoveEnvironment(ctx, admin, "nope", "dev")
	require.ErrorIs(t, err, application.ErrNotFound)
	_, err = svc.SetEnvironmentRules(ctx, admin, "shop", "qa", onlyPeople())
	require.ErrorContains(t, err, `no environment "qa"`)
	_, err = svc.SetEnvironmentRules(ctx, admin, "nope", "dev", onlyPeople())
	require.ErrorIs(t, err, application.ErrNotFound)
	require.ErrorIs(t, svc.DeleteVariable(ctx, joe, "shop", "", "A"), application.ErrNotAllowed)
	_, err = svc.Variables(ctx, jane, "nope")
	require.ErrorIs(t, err, application.ErrNotFound)

	svc.Environments = nil
	_, err = svc.RemoveEnvironment(ctx, admin, "shop", "dev")
	require.ErrorIs(t, err, errNoEnvironments)
	_, err = svc.SetEnvironmentRules(ctx, admin, "shop", "dev", onlyPeople())
	require.ErrorIs(t, err, errNoEnvironments)
	_, err = svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "qa"}, "")
	require.ErrorIs(t, err, errNoEnvironments)
	_, err = svc.RollbackIn(ctx, admin, "shop", "dev", 0)
	require.Error(t, err)
	require.ErrorIs(t, svc.DeleteVariable(ctx, jane, "shop", "", "A"), errNoEnvironments)
}

// A promote or rollback to a release that can no longer be read changes
// nothing (#2696).
func TestEnvironmentMovesToAnUnreadableRelease(t *testing.T) {
	ctx := context.Background()
	svc, store := envFixture(t)
	_, err := svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)
	_, err = svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)

	store.apps["app_shop"].Environments[0].Release = 99
	_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
	require.Error(t, err, "release 99 is not recorded")

	store.apps["app_shop"].Environments[0].Release = 2
	svc.Environments = nil
	_, err = svc.RollbackIn(ctx, admin, "shop", "dev", 0)
	require.ErrorIs(t, err, errNoEnvironments)
	svc.Environments = store

	store.releases["app_shop"] = store.releases["app_shop"][1:]
	_, err = svc.RollbackIn(ctx, admin, "shop", "dev", 1)
	require.Error(t, err, "release 1 is gone")
}

// siteEnvFixture is envFixture with a site, shop-web, whose dev and prod
// environments are coupled parts of shop (#2709).
func siteEnvFixture(t *testing.T) (*Service, *fakeSites) {
	t.Helper()
	svc, _ := envFixture(t)
	sites := &fakeSites{owner: jane.Email, latest: 5, step: map[string]int{"prod": 4}, releases: map[int]bool{3: true, 4: true, 5: true}}
	svc.Sites = sites
	for _, id := range []string{"shop-web/dev", "shop-web/prod"} {
		_, err := svc.AddPartMode(context.Background(), jane, "shop", application.Part{Kind: application.KindSite, ID: id, ReleaseMode: application.ModeCoupled})
		require.NoError(t, err)
	}
	return svc, sites
}

// A site environment part calls the application environment of its name,
// so one naming an environment the application lacks is refused, and an
// environment a part calls cannot be removed (#2709).
func TestSitePartsCallTheirEnvironment(t *testing.T) {
	ctx := context.Background()
	svc, _ := siteEnvFixture(t)
	_, err := svc.AddPartMode(ctx, jane, "shop", application.Part{Kind: application.KindSite, ID: "shop-web/staging"})
	require.ErrorContains(t, err, "would call environment staging of application \"shop\", which it does not have (it has dev, prod); add environment staging first")
	_, err = svc.RemoveEnvironment(ctx, admin, "shop", "dev")
	require.ErrorContains(t, err, "dev can't be removed: site part shop-web/dev calls it. Remove that site part first")

	_, err = svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "staging"}, "dev")
	require.NoError(t, err)
	_, err = svc.AddPartMode(ctx, jane, "shop", application.Part{Kind: application.KindSite, ID: "shop-web/staging"})
	require.NoError(t, err, "once the application has staging, its part is added")
}

// A release moves only the site parts calling the first environment; a
// promote moves the target's to the site release the source ran with it; a
// rollback returns only the parts calling the environment it moves (#2709).
func TestSitePartsMoveWithTheirEnvironment(t *testing.T) {
	ctx := context.Background()
	svc, sites := siteEnvFixture(t)

	first, err := svc.Release(ctx, admin, "shop", "first")
	require.NoError(t, err)
	assert.Equal(t, []pinCall{{admin.Email, "shop-web", "dev", 5}}, sites.pins, "the release moves dev's site part only")

	sites.pins = nil
	_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err)
	assert.Equal(t, []pinCall{{admin.Email, "shop-web", "prod", 5}}, sites.pins, "prod's part moves to the site release dev ran with release %d", first.Number)

	sites.latest = 6
	sites.releases[6] = true
	sites.pins = nil
	_, err = svc.Release(ctx, admin, "shop", "second")
	require.NoError(t, err)
	assert.Equal(t, []pinCall{{admin.Email, "shop-web", "dev", 6}}, sites.pins)

	sites.pins = nil
	_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err)
	assert.Equal(t, []pinCall{{admin.Email, "shop-web", "prod", 6}}, sites.pins)

	sites.pins = nil
	_, err = svc.RollbackIn(ctx, admin, "shop", "prod", 0)
	require.NoError(t, err)
	assert.Equal(t, []pinCall{{admin.Email, "shop-web", "prod", 5}}, sites.pins, "a rollback in prod returns prod's part only")

	sites.pins = nil
	_, err = svc.RollbackIn(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err)
	assert.Equal(t, []pinCall{{admin.Email, "shop-web", "dev", 5}}, sites.pins, "a rollback in dev returns dev's part only")
}

// A release needs nothing of a later environment's site part: it takes the
// pin of the site's part calling the first environment, so a site whose
// environment before prod serves no release does not refuse it (#2709).
func TestARelease_NeedsNoStepOfALaterSitePart(t *testing.T) {
	ctx := context.Background()
	svc, sites := siteEnvFixture(t)
	sites.step["prod"] = 0
	rel, err := svc.Release(ctx, admin, "shop", "first")
	require.NoError(t, err, "prod's part does not move on a release, so its own step is not what pins it")
	pins := map[string]int{}
	for _, p := range rel.Pins {
		pins[p.PartID] = p.Version
	}
	assert.Equal(t, map[string]int{"shop-web/dev": 5, "shop-web/prod": 5}, map[string]int{"shop-web/dev": pins["shop-web/dev"], "shop-web/prod": pins["shop-web/prod"]})
}

// What an environment that requires approval runs is changed by a person.
func TestAnAgentDoesNotChangeAnApprovedEnvironment(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)
	agent := admin
	agent.Agent = true
	_, err := svc.SetEnvironmentRules(ctx, agent, "shop", "prod", onlyPeople())
	require.NoError(t, err, "an agent may ask for approval")

	_, err = svc.SetEnvironmentRules(ctx, agent, "shop", "prod", openToAll())
	require.ErrorIs(t, err, application.ErrApprovalRequired)
	_, err = svc.RemovePart(ctx, agent, "shop", application.KindScript, scriptA)
	require.ErrorIs(t, err, application.ErrApprovalRequired)
	require.ErrorIs(t, svc.Delete(ctx, agent, "shop"), application.ErrApprovalRequired)
	_, err = svc.Release(ctx, agent, "shop", "")
	require.NoError(t, err, "a release lands in dev, which needs none")

	_, err = svc.SetEnvironmentRules(ctx, admin, "shop", "dev", onlyPeople())
	require.NoError(t, err)
	_, err = svc.Release(ctx, agent, "shop", "")
	require.ErrorIs(t, err, application.ErrApprovalRequired)

	_, err = svc.SetEnvironmentRules(ctx, admin, "shop", "prod", openToAll())
	require.NoError(t, err, "a person does")
	_, err = svc.RemovePart(ctx, agent, "shop", application.KindScript, scriptA)
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, agent, "shop"))
}

func onlyPeople() application.EnvironmentRules {
	return application.EnvironmentRules{WhoMayRelease: new(releasepolicy.People)}
}

func openToAll() application.EnvironmentRules {
	return application.EnvironmentRules{WhoMayRelease: new(releasepolicy.Anyone)}
}

// TestSetEnvironmentRules_AnAgentLoosensNothingWherePeopleRelease: released
// versions only is its own setting (#2938), and an agent takes neither off
// where only people release.
func TestSetEnvironmentRules_AnAgentLoosensNothingWherePeopleRelease(t *testing.T) {
	agent := admin
	agent.Agent = true
	e := &application.Environment{Name: "prod", WhoMayRelease: releasepolicy.People, ReleasedOnly: true}
	assert.Error(t, appgate.OnlyPeople(agent, &application.Application{Name: "shop"}, e))
	e.WhoMayRelease = releasepolicy.Anyone
	assert.NoError(t, appgate.OnlyPeople(agent, &application.Application{Name: "shop"}, e), "released versions only does not decide who releases")
}

func TestSetEnvironmentRules_RefusesNothingAndNonsense(t *testing.T) {
	svc := &Service{}
	_, err := svc.SetEnvironmentRules(context.Background(), admin, "shop", "prod", application.EnvironmentRules{})
	assert.ErrorContains(t, err, "who_may_release")
	_, err = svc.SetEnvironmentRules(context.Background(), admin, "shop", "prod", application.EnvironmentRules{WhoMayRelease: new("robots")})
	assert.ErrorContains(t, err, "robots")
}

// Adding a second environment to an application whose only environment was
// never released first pins that environment at what it runs (#3244): the
// release holds each script's running version and each asset's served one,
// never a newer one, says why it was made, and is recorded as the platform's.
func TestAddEnvironmentPinsWhatTheOnlyEnvironmentRuns(t *testing.T) {
	ctx := context.Background()
	svc, store, scripts, assets, _ := fixture()
	svc.Environments = store
	store.vars = map[string][]application.Variable{}
	a, err := svc.Create(ctx, jane, application.Application{Name: "shop", Environments: []application.Environment{{Name: "prod"}}})
	require.NoError(t, err)
	_, err = svc.AddPart(ctx, jane, a.ID, application.KindScript, scriptA)
	require.NoError(t, err)
	holdAsset(t, store)
	scripts.scripts[scriptA].Version = 8
	assets.assets["as1"].CurrentVersion = 5
	assets.assets["as1"].PublishedVersion = 4

	got, err := svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "dev"}, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"dev", "prod"}, []string{got.Environments[0].Name, got.Environments[1].Name})
	require.Len(t, store.releases[a.ID], 1, "one release, made by the platform")
	rel := store.releases[a.ID][0]
	assert.Equal(t, application.ActionPin, rel.Action)
	assert.Equal(t, application.PinnedBy, rel.CreatedBy)
	assert.Contains(t, rel.Note, "when environment dev was added, to keep prod running what it ran")
	assert.ElementsMatch(t, []application.Pin{
		{Kind: application.KindScript, PartID: scriptA, Version: 8},
		{Kind: application.KindAsset, PartID: "as1", Version: 4},
	}, rel.Pins, "what runs now: the script's newest save, the asset's published version")
	assert.Equal(t, 8, store.held["script/"+scriptA], "prod is held at the version it ran")

	_, err = svc.AddEnvironment(ctx, admin, "shop", application.Environment{Name: "stage"}, "dev")
	require.NoError(t, err)
	assert.Len(t, store.releases[a.ID], 1, "a third environment pins nothing: the last already runs a release")
}

// An application with no script or asset part, or whose only environment was
// released, gets no platform release; a pin that cannot be recorded adds no
// environment.
func TestAddEnvironmentPinsOnlyWhatNeedsIt(t *testing.T) {
	ctx := context.Background()
	svc, store, scripts, _, _ := fixture()
	svc.Environments = store
	store.vars = map[string][]application.Variable{}
	a, err := svc.Create(ctx, jane, application.Application{Name: "empty", Environments: []application.Environment{{Name: "prod"}}})
	require.NoError(t, err)
	_, err = svc.AddEnvironment(ctx, admin, "empty", application.Environment{Name: "dev"}, "")
	require.NoError(t, err)
	assert.Empty(t, store.releases[a.ID], "nothing to pin")

	b, err := svc.Create(ctx, jane, application.Application{Name: "failing", Environments: []application.Environment{{Name: "prod"}}})
	require.NoError(t, err)
	_, err = svc.AddPart(ctx, jane, b.ID, application.KindScript, scriptA)
	require.NoError(t, err)
	store.failRec = errors.New("down")
	_, err = svc.AddEnvironment(ctx, admin, "failing", application.Environment{Name: "dev"}, "")
	require.ErrorContains(t, err, "pinning what prod runs")
	store.failRec = nil
	again, _ := svc.Find(ctx, "failing")
	assert.Len(t, again.Environments, 1, "no environment was added")

	delete(scripts.scripts, scriptA)
	_, err = svc.AddEnvironment(ctx, admin, "failing", application.Environment{Name: "dev"}, "")
	require.ErrorContains(t, err, "nothing was added")
}
