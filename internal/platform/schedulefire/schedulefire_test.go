package schedulefire

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type envs struct {
	res *appenv.Script
	err error
}

func (e envs) ForScript(context.Context, string, string) (*appenv.Script, error) { return e.res, e.err }

type versions struct {
	v   *script.Version
	err error
}

func (s versions) GetVersion(context.Context, string, int) (*script.Version, error) {
	return s.v, s.err
}

func TestResolve(t *testing.T) {
	ctx := context.Background()
	sc := &script.Script{ID: "s1", Name: "daily", Enabled: true, Status: script.StatusActive, Version: 4}
	sched := &script.Schedule{CronSpec: "0 7 * * *", Timezone: "UTC"}
	fire := time.Date(2026, 8, 14, 7, 0, 0, 0, time.UTC)
	ok := versions{v: &script.Version{ID: "v4", Version: 4}}

	v, _, err := Reader{Environments: nil, Saved: ok}.Resolve(ctx, sc, sched, fire)
	require.NoError(t, err)
	assert.Equal(t, 4, v.Version)

	refused := func(e envs, vs versions, sc *script.Script, sched *script.Schedule, want string) {
		t.Helper()
		_, _, err := Reader{Environments: e, Saved: vs}.Resolve(ctx, sc, sched, fire)
		r := Refused(err)
		require.NotNil(t, r, "%v", err)
		assert.Contains(t, r.Reason, want)
	}
	none := envs{res: &appenv.Script{}}
	off := *sc
	off.Enabled = false
	refused(none, ok, &off, sched, "disabled")
	refused(envs{res: &appenv.Script{OK: true, Environment: "prod", Last: true, ReleasedOnly: true}}, ok, sc, sched, "released versions only")
	refused(none, versions{}, sc, sched, "missing from its history")

	secret := &script.Schedule{CronSpec: "0 7 * * *", Timezone: "UTC", Params: map[string]any{"rows": "hunter2"}}
	typed := versions{v: &script.Version{ID: "v4", Version: 4, Params: []script.Param{{Name: "rows", Type: script.ParamTypeInt}}}}
	_, _, err = Reader{Environments: none, Saved: typed}.Resolve(ctx, sc, secret, fire)
	require.NotNil(t, Refused(err))
	assert.Contains(t, err.Error(), `"rows"`)
	assert.NotContains(t, err.Error(), "hunter2", "an argument's value is never in the reason")

	for _, failed := range []error{
		second(Reader{Environments: envs{err: errors.New("down")}, Saved: ok}.Resolve(ctx, sc, sched, fire)),
		second(Reader{Environments: none, Saved: versions{err: errors.New("down")}}.Resolve(ctx, sc, sched, fire)),
		second(Reader{Environments: none, Saved: ok}.Resolve(ctx, sc, &script.Schedule{CronSpec: "never"}, fire)),
	} {
		require.Error(t, failed)
		assert.Nil(t, Refused(failed), "a failed read is no refusal")
	}
}

func second(_ *script.Version, _ map[string]any, err error) error { return err }
