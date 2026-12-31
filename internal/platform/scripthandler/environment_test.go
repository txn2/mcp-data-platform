package scripthandler

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// envs answers the environments of the one application holding s1.
type envs struct{ err error }

func (e envs) ForScript(_ context.Context, scriptID, env string) (*appenv.Script, error) {
	if e.err != nil {
		return nil, e.err
	}
	if scriptID != "s1" {
		return &appenv.Script{}, nil
	}
	if env != "dev" && env != "prod" {
		return nil, appenv.ErrNoEnvironment
	}
	return &appenv.Script{OK: true, Environment: env}, nil
}

func (e envs) EnvironmentNames(_ context.Context, scriptID string) ([]string, error) {
	if e.err != nil {
		return nil, e.err
	}
	if scriptID != "s1" {
		return []string{}, nil
	}
	return []string{"dev", "prod"}, nil
}

// webhookEnvs is the world's webhooks, able to set a handler's environment.
type webhookEnvs struct{ *webhooks }

func (h webhookEnvs) SetHandlerEnvironment(_ context.Context, id, env, _ string, enabled *bool) error {
	x := h.byID[id]
	for otherID, o := range h.byID {
		if otherID != id && o.ScriptID == x.ScriptID && o.Source == x.Source && o.Environment == env {
			return scriptevents.ErrHandlerTaken
		}
	}
	x.Environment = env
	if enabled != nil {
		x.Enabled = *enabled
	}
	h.byID[id] = x
	return nil
}

// lastEnvs answers like envs, prod being the application's last
// environment.
type lastEnvs struct{ envs }

func (e lastEnvs) ForScript(ctx context.Context, scriptID, env string) (*appenv.Script, error) {
	if scriptID == "s1" && env == "" {
		env = "prod"
	}
	res, err := e.envs.ForScript(ctx, scriptID, env)
	if res != nil && res.OK {
		res.Last = res.Environment == "prod"
	}
	return res, err
}

// A schedule or webhook handler of an application's script names the
// environment its runs execute in (#2696).
func TestHandlerEnvironment(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	app := w.add("s1", "daily", "jane@example.com", mainSource)
	loose := w.add("s2", "loose", "jane@example.com", mainSource)
	svc := w.service()
	svc.Environments = envs{}
	svc.Webhooks = webhookEnvs{w.webhooks}

	out, err := svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindSchedule, Cron: "@daily", Environment: "dev"})
	require.NoError(t, err)
	assert.Equal(t, "dev", out[fieldEnvironment])
	id, _ := out[fieldHandler].(string)
	out, err = svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindSchedule, Handler: id, Cron: "@hourly"})
	require.NoError(t, err)
	assert.Equal(t, "dev", out[fieldEnvironment], "a change that names none keeps the handler's")

	_, err = svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindSchedule, Cron: "@weekly", Environment: "qa"})
	require.ErrorIs(t, err, ErrInvalid)
	_, err = svc.Set(ctx, SetRequest{Caller: admin, Script: loose, Kind: KindSchedule, Cron: "@weekly", Environment: "dev"})
	require.ErrorContains(t, err, "belongs to no application")

	wh, err := svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindWebhook, EventSource: "shop", Environment: "dev"})
	require.NoError(t, err)
	assert.Equal(t, "dev", wh[fieldEnvironment])
	whID, _ := wh[fieldHandler].(string)
	wh, err = svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindWebhook, EventSource: "shop", Handler: whID, Environment: "prod"})
	require.NoError(t, err)
	assert.Equal(t, "prod", wh[fieldEnvironment])

	names, err := svc.EnvironmentNames(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, []string{"dev", "prod"}, names)

	svc.Environments = envs{err: errors.New("down")}
	_, err = svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindSchedule, Cron: "@weekly", Environment: "dev"})
	require.Error(t, err)
	_, err = svc.EnvironmentNames(ctx, "s1")
	require.Error(t, err)

	svc.Environments = nil
	names, err = svc.EnvironmentNames(ctx, "s1")
	require.NoError(t, err)
	assert.Empty(t, names)
	_, err = svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindSchedule, Cron: "@weekly", Environment: "dev"})
	require.ErrorIs(t, err, ErrInvalid)

	svc.Environments = envs{}
	svc.Webhooks = w.webhooks
	orders, err := svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindWebhook, EventSource: "orders", Environment: "dev"})
	require.NoError(t, err, "a handler is added in its environment")
	ordersID, _ := orders[fieldHandler].(string)
	_, err = svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindWebhook, EventSource: "orders", Handler: ordersID, Environment: "prod"})
	require.ErrorContains(t, err, "run in no environment", "a store that cannot move a handler refuses the move")
}

// handler_environment points an existing schedule or webhook handler at an
// environment (#2696).
func TestSetEnvironment(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	app := w.add("s1", "daily", "jane@example.com", mainSource)
	svc := w.service()
	svc.Environments = envs{}
	svc.Webhooks = webhookEnvs{w.webhooks}
	sched, err := svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindSchedule, Cron: "@daily"})
	require.NoError(t, err)
	id, _ := sched[fieldHandler].(string)
	out, err := svc.SetEnvironment(ctx, id, "dev", admin)
	require.NoError(t, err)
	assert.Equal(t, "dev", out[fieldEnvironment])
	_, err = svc.SetEnvironment(ctx, id, "", admin)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = svc.SetEnvironment(ctx, id, "qa", admin)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = svc.SetEnvironment(ctx, "nope", "dev", admin)
	require.Error(t, err)

	wh, err := svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: KindWebhook, EventSource: "shop"})
	require.NoError(t, err)
	whID, _ := wh[fieldHandler].(string)
	out, err = svc.SetEnvironment(ctx, whID, "prod", admin)
	require.NoError(t, err)
	assert.Equal(t, "prod", out[fieldEnvironment])

	ep, err := svc.Set(ctx, SetRequest{
		Caller: admin, Script: w.add("s3", "ep", "jane@example.com", endpointSource), Kind: KindEndpoint,
		Endpoint: epcmd.Input{Endpoint: "daily-ep", AuthMode: epbinding.AuthAuthenticated},
	})
	require.NoError(t, err)
	epID, _ := ep[fieldHandler].(string)
	svc.Environments = everyScript{}
	_, err = svc.SetEnvironment(ctx, epID, "dev", admin)
	require.ErrorContains(t, err, "only a schedule, webhook, data or project handler")
}

// everyScript holds every script in an application with dev.
type everyScript struct{}

func (everyScript) ForScript(context.Context, string, string) (*appenv.Script, error) {
	return &appenv.Script{OK: true, Environment: "dev"}, nil
}

// releasedEnvs is an environment that runs released versions alone, holding
// version of s1 (0 is none).
type releasedEnvs struct {
	version int
	last    bool // the last of several, which runs what is promoted to it
}

func (e releasedEnvs) ForScript(context.Context, string, string) (*appenv.Script, error) {
	return &appenv.Script{OK: true, Environment: "prod", Version: e.version, ReleasedOnly: !e.last, Last: e.last}, nil
}

// savedVersions reads every version of a script as saved.
type savedVersions struct{ err error }

func (s savedVersions) GetVersion(_ context.Context, id string, v int) (*script.Version, error) {
	return &script.Version{ScriptID: id, Version: v}, s.err
}

// A handler answers with the version its runs execute, and one that will run
// nothing says why (#2936, #2943).
func TestHandlerSaysWhatItRuns(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	app := w.add("s1", "daily", "jane@example.com", mainSource)
	svc := w.service()
	svc.Webhooks, svc.Saved = webhookEnvs{w.webhooks}, savedVersions{}
	set := func(kind string) map[string]any {
		out, err := svc.Set(ctx, SetRequest{Caller: admin, Script: app, Kind: kind, Cron: "@daily", EventSource: "shop", Environment: "prod"})
		require.NoError(t, err)
		return out
	}
	svc.Environments = releasedEnvs{}
	var schedule string
	for _, kind := range []string{KindSchedule, KindWebhook} {
		out := set(kind)
		assert.Contains(t, out["message"], "It will not run in environment prod yet", kind)
		id := idOf(t, out)
		if kind == KindSchedule {
			schedule = id
		}
		got, err := svc.Get(ctx, id, admin)
		require.NoError(t, err)
		assert.NotEmpty(t, got[fieldCannotRun], kind)
		assert.NotContains(t, got, fieldRunsVersion)

		svc.Environments = releasedEnvs{version: 1}
		got, err = svc.Get(ctx, id, admin)
		require.NoError(t, err)
		assert.Equal(t, 1, got[fieldRunsVersion], kind)
		assert.NotContains(t, got, fieldCannotRun)
		svc.Environments = releasedEnvs{}
	}
	svc.Environments = releasedEnvs{version: 1}
	assert.Contains(t, set(KindWebhook)["message"], "It runs version 1 in environment prod.")

	// A version that cannot be read is neither.
	svc.Saved = savedVersions{err: errors.New("down")}
	list, err := svc.Get(ctx, schedule, admin)
	require.NoError(t, err)
	assert.NotContains(t, list, fieldCannotRun)
	assert.NotContains(t, list, fieldRunsVersion)
}

// An address can be set before the first promotion: until then it serves the
// version the script itself names. An environment that cannot be read is the
// platform's failure.
func TestServedVersion(t *testing.T) {
	w := newWorld()
	sc := w.add("s1", "daily", "jane@example.com", mainSource)
	svc := w.service()
	for name, tc := range map[string]struct {
		envs appenv.Resolver
		want int
	}{
		"no release holds it": {envs: releasedEnvs{}, want: sc.RunVersion()},
		"nothing is promoted": {envs: releasedEnvs{last: true}, want: sc.RunVersion()},
		"a release holds it":  {envs: releasedEnvs{version: 7}, want: 7},
	} {
		svc.Environments = tc.envs
		got, err := svc.ServedVersion(t.Context(), sc)
		require.NoError(t, err, name)
		assert.Equal(t, tc.want, got, name)
	}
	svc.Environments = envs{err: errors.New("down")}
	_, err := svc.ServedVersion(t.Context(), sc)
	assert.True(t, Failed(err), "%v", err)
}

// paramVersions is savedVersions whose versions declare params.
type paramVersions struct {
	params []script.Param
	err    error
}

func (p paramVersions) GetVersion(_ context.Context, id string, v int) (*script.Version, error) {
	return &script.Version{ScriptID: id, Version: v, Params: p.params}, p.err
}

// handler_set refuses a webhook handler no event could start a run for, with
// the sentence the handler would show, and a handler that already exists keeps
// its row and shows it (#3193).
func TestWebhookHandler_RefusedWhenNoEventCouldStartARun(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	daily := w.add("s1", "daily", "jane@example.com", mainSource)
	svc := w.service()
	svc.Webhooks, svc.Saved = webhookEnvs{w.webhooks}, savedVersions{}
	set := func(env string) (map[string]any, error) {
		return svc.Set(ctx, SetRequest{Caller: admin, Script: daily, Kind: KindWebhook, EventSource: "shop", Environment: env})
	}
	needs := "the script needs a value for `region`, and an event gives it none; give `region` a default in the script"
	region := paramVersions{params: []script.Param{{Name: "region", Type: script.ParamTypeString, Required: true}}}

	svc.Saved = region
	_, err := set("")
	require.ErrorIs(t, err, ErrInvalid)
	assert.Equal(t, needs, err.Error())
	assert.Empty(t, w.webhooks.byID)

	daily.Enabled = false
	_, err = set("")
	require.ErrorIs(t, err, ErrInvalid)
	assert.Equal(t, "the script is disabled", err.Error())
	daily.Enabled = true

	svc.Saved = paramVersions{err: errDown}
	_, err = set("")
	require.True(t, Failed(err), "a version that could not be read is the store's failure")

	svc.Saved = savedVersions{}
	out, err := set("")
	require.NoError(t, err)
	id := idOf(t, out)
	svc.Saved = region
	kept := w.webhooks.byID[id]
	kept.NotRun = &scriptevents.NotRun{Count: 3, EventID: "evt_7c1e90", ReceivedAt: fakeEpoch, Reason: needs}
	w.webhooks.byID[id] = kept
	_, err = set("")
	require.ErrorIs(t, err, ErrInvalid)
	got, err := svc.Get(ctx, id, admin)
	require.NoError(t, err)
	assert.Equal(t, needs, got[fieldCannotRun])
	assert.Equal(t, kept.NotRun, got["events_not_run"])

	// An environment with no release that holds the script is saved and said,
	// whatever the script's newest version declares.
	svc.Environments = releasedEnvs{}
	out, err = svc.SetEnvironment(ctx, id, "prod", admin)
	require.NoError(t, err)
	assert.Contains(t, out[fieldCannotRun], "released versions only")
	svc.Environments = releasedEnvs{version: 2}
	_, err = svc.SetEnvironment(ctx, id, "prod", admin)
	require.ErrorIs(t, err, ErrInvalid, "a move to an environment whose version needs a value is refused too")
	svc.Environments = envs{err: errDown}
	_, err = set("")
	require.True(t, Failed(err))
}
