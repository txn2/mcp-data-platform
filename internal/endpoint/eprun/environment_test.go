package eprun

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
)

// envResolver answers each environment of one application.
type envResolver struct {
	envs map[string]appenv.Script
	err  error
}

func (e envResolver) ForScript(_ context.Context, _, env string) (*appenv.Script, error) {
	if e.err != nil {
		return nil, e.err
	}
	if env == "" {
		env = "prod"
	}
	s, ok := e.envs[env]
	if !ok {
		return nil, appenv.ErrNoEnvironment
	}
	return &s, nil
}

const envSource = `
def handle(req):
    """Says where it runs."""
    return {"status": 200, "json": {"env": platform.environment(), "base": platform.env("API_BASE"), "v": "%s"}}
`

// An endpoint answers in each environment with that environment's pinned
// version and variables (#2696).
func TestResolveIn_RunsTheEnvironmentsVersionAndVariables(t *testing.T) {
	f := newFixture(t, envSource[:len(envSource)-1]+"\n")
	f.scripts.save(envSource)
	st := f.bindings.stamps["orders"]
	st.Application = "app_1"
	f.bindings.stamps["orders"] = st
	f.runner.Environments = envResolver{envs: map[string]appenv.Script{
		"prod": {OK: true, Environment: "prod", Version: 2, Variables: map[string]string{"API_BASE": "https://pay.example.com"}},
		"dev":  {OK: true, Environment: "dev", Version: 1, Variables: map[string]string{"API_BASE": "https://sandbox.example.com"}},
		"qa":   {OK: true, Environment: "qa"},
	}}
	ctx := context.Background()
	get := Request{Method: "GET", Path: "/x", Params: map[string]string{"id": "1"}}

	prod, err := f.runner.ResolveIn(ctx, "orders", "")
	require.NoError(t, err)
	assert.Equal(t, "prod", prod.Environment)
	body := decode(t, f.runner.Serve(ctx, prod, get).Body)
	assert.Equal(t, map[string]any{"env": "prod", "base": "https://pay.example.com", "v": "%s"}, body)

	dev, err := f.runner.ResolveIn(ctx, "orders", "dev")
	require.NoError(t, err)
	assert.Equal(t, 1, dev.Version.Version)
	body = decode(t, f.runner.Serve(ctx, dev, get).Body)
	assert.Equal(t, "dev", body["env"])
	assert.Equal(t, "https://sandbox.example.com", body["base"])
	again, err := f.runner.ResolveIn(ctx, "orders", "dev")
	require.NoError(t, err)
	assert.Same(t, dev.program, again.program, "the environment's compiled module is kept while its version holds")

	_, err = f.runner.ResolveIn(ctx, "orders", "qa")
	require.ErrorIs(t, err, ErrNoEnvironment, "an environment running no release answers nothing")
	_, err = f.runner.ResolveIn(ctx, "orders", "stage")
	require.ErrorIs(t, err, ErrNoEnvironment)

	f.runner.Environments = envResolver{err: errors.New("down")}
	_, err = f.runner.ResolveIn(ctx, "orders", "dev")
	require.ErrorContains(t, err, "environment")
	f.runner.Environments = envResolver{envs: map[string]appenv.Script{"prod": {}}}
	_, err = f.runner.ResolveIn(ctx, "orders", "dev")
	require.ErrorIs(t, err, ErrNoEnvironment)
	got, err := f.runner.ResolveIn(ctx, "orders", "")
	require.NoError(t, err)
	assert.Empty(t, got.Environment)
}

// An endpoint whose script no application holds answers only outside any
// environment.
func TestResolveIn_AScriptInNoApplication(t *testing.T) {
	f := newFixture(t, lookupSource)
	ctx := context.Background()
	_, err := f.runner.ResolveIn(ctx, "orders", "dev")
	require.ErrorIs(t, err, ErrNoEnvironment)
	got, err := f.runner.ResolveIn(ctx, "orders", "")
	require.NoError(t, err)
	assert.Empty(t, got.Environment)
}

// A public form's approved version runs in the same environment (#2696).
func TestTargetIn_CarriesTheEnvironmentToThePublicVersion(t *testing.T) {
	tg := &Target{public: &Target{}}
	out := tg.in(&appenv.Script{Environment: "dev", Variables: map[string]string{"A": "1"}})
	assert.Equal(t, "dev", out.Environment)
	assert.Equal(t, "dev", out.public.Environment)
	assert.Equal(t, "1", out.public.variables["A"])
	assert.Empty(t, tg.public.Environment, "the held target is not changed")
}

// The application's last environment named answers as "" does: the only
// environment of an application never released serves the script's run
// version on a site calling prod by name (#2709). Once there are several,
// the last serves what its release pins and nothing before one (#3244).
func TestResolveIn_TheLastEnvironmentNamedRunsAsTheBareName(t *testing.T) {
	f := newFixture(t, envSource[:len(envSource)-1]+"\n")
	f.scripts.save(envSource)
	st := f.bindings.stamps["orders"]
	st.Application = "app_1"
	f.bindings.stamps["orders"] = st
	ctx := context.Background()
	f.runner.Environments = envResolver{envs: map[string]appenv.Script{
		"prod": {OK: true, Environment: "prod", Last: true, Single: true},
	}}
	prod, err := f.runner.ResolveIn(ctx, "orders", "prod")
	require.NoError(t, err)
	assert.Equal(t, "prod", prod.Environment)

	f.runner.Environments = envResolver{envs: map[string]appenv.Script{
		"prod": {OK: true, Environment: "prod", Last: true},
		"dev":  {OK: true, Environment: "dev"},
	}}
	_, err = f.runner.ResolveIn(ctx, "orders", "prod")
	require.ErrorIs(t, err, ErrNoEnvironment, "the last of several runs nothing before a release holds the script")
	_, err = f.runner.ResolveIn(ctx, "orders", "dev")
	require.ErrorIs(t, err, ErrNoEnvironment, "an earlier environment with no release still answers nothing")
}

// An environment that requires approval answers with its release alone,
// however the endpoint is addressed.
func TestResolveIn_ApprovalServesTheRelease(t *testing.T) {
	f := newFixture(t, envSource[:len(envSource)-1]+"\n")
	f.scripts.save(envSource)
	st := f.bindings.stamps["orders"]
	st.Application = "app_1"
	f.bindings.stamps["orders"] = st
	ctx := context.Background()
	serve := func(version int) (*Target, error) {
		f.runner.Environments = envResolver{envs: map[string]appenv.Script{
			"prod": {OK: true, Environment: "prod", Last: true, ReleasedOnly: true, Version: version},
		}}
		return f.runner.ResolveIn(ctx, "orders", "")
	}
	tg, err := serve(1)
	require.NoError(t, err)
	assert.Equal(t, 1, tg.Version.Version, "a version saved since the release is not served")
	assert.Equal(t, "prod", tg.Environment)
	tg, err = serve(2)
	require.NoError(t, err)
	assert.Equal(t, 2, tg.Version.Version)
	_, err = serve(0)
	require.ErrorIs(t, err, ErrNoEnvironment, "with no release it answers nothing")
}

// Approving a version ahead of the release leaves the form open at the approved
// version the release holds (#3584); with none of them approved it is closed.
func TestResolveIn_AnApprovalAheadOfTheReleaseClosesNoForm(t *testing.T) {
	f, _ := formFixture(t)
	f.bindings.byName["orders"].AuthMode = epbinding.AuthPublic
	f.scripts.save(strings.Replace(contactForm, "Thanks, we will write back.", "Version two thanks.", 1))
	f.scripts.save(strings.Replace(contactForm, "Thanks, we will write back.", "Version three thanks.", 1))
	st := f.bindings.stamps["orders"]
	st.Application = "app_1"
	serve := func(released, approved int, all string) *Target {
		t.Helper()
		st.ApprovedVersion, st.ApprovedVersions = approved, all
		f.bindings.stamps["orders"] = st
		f.runner.Environments = envResolver{envs: map[string]appenv.Script{
			"prod": {OK: true, Environment: "prod", Last: true, ReleasedOnly: true, Version: released},
		}}
		tg, err := f.runner.ResolveIn(context.Background(), "orders", "")
		require.NoError(t, err)
		assert.Equal(t, released, tg.Version.Version)
		return tg
	}
	assert.Equal(t, 1, serve(1, 1, "1").PublicVersion())
	ahead := serve(1, 2, "2,1")
	assert.Equal(t, 1, ahead.PublicVersion(), "the approval of version 2 waits for its release")
	assert.Equal(t, "prod", ahead.public.Environment)
	assert.Same(t, ahead.public.program, serve(1, 2, "2,1").public.program, "its compiled module is kept")
	assert.Equal(t, 1, serve(2, 3, "3,1").PublicVersion(), "an older approved one until version 2 is approved")
	assert.Equal(t, 3, serve(3, 3, "3,1").PublicVersion())
	assert.Zero(t, serve(1, 2, "2").PublicVersion(), "nothing the release holds is approved")
}
