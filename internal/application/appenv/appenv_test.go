package appenv

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

type resolver struct {
	res *Script
	err error
}

func (r resolver) ForScript(context.Context, string, string) (*Script, error) { return r.res, r.err }

// The version a run executes and the environment it reads (#2696).
func TestRunVersionIn(t *testing.T) {
	ctx := context.Background()
	sc := &script.Script{ID: "s1", Name: "api", Version: 5, ReleasedVersion: 3}
	v, err := RunVersionIn(ctx, nil, sc, "")
	require.NoError(t, err)
	assert.Equal(t, 3, v, "the last environment is the released version, read with no lookup")

	_, err = RunVersionIn(ctx, nil, sc, "dev")
	require.ErrorContains(t, err, "keeps no application environments")
	_, err = RunVersionIn(ctx, resolver{err: ErrNoEnvironment}, sc, "dev")
	require.ErrorContains(t, err, `has no environment "dev"`)
	_, err = RunVersionIn(ctx, resolver{err: errors.New("down")}, sc, "dev")
	require.ErrorContains(t, err, "down")
	_, err = RunVersionIn(ctx, resolver{res: &Script{}}, sc, "dev")
	require.ErrorContains(t, err, "belongs to no application")
	_, err = RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "dev"}}, sc, "dev")
	require.ErrorContains(t, err, "runs no release")
	v, err = RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "dev", Version: 4}}, sc, "dev")
	require.NoError(t, err)
	assert.Equal(t, 4, v)
	v, err = RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "prod", Last: true, Single: true}}, sc, "prod")
	require.NoError(t, err)
	assert.Equal(t, 3, v, "the only environment named runs what \"\" does, released or not (#2709)")
}

// Once an application has several environments, a save reaches none of them
// until a release holds it, the last included (#3244).
func TestRunVersionIn_TheLastOfSeveralRunsItsPin(t *testing.T) {
	ctx := context.Background()
	sc := &script.Script{ID: "s1", Name: "api", Version: 9}
	for _, env := range []string{"", "prod"} {
		v, err := RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "prod", Last: true, Version: 8}}, sc, env)
		require.NoError(t, err)
		assert.Equal(t, 8, v, "the pinned version, not the newest save")
		_, err = RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "prod", Last: true}}, sc, env)
		require.ErrorContains(t, err, "runs in prod, the application's last environment, once a release holds it")
	}
	v, err := RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "prod", Last: true, Single: true, Version: 8}}, sc, "")
	require.NoError(t, err)
	assert.Equal(t, 9, v, "an application's only environment runs each save at once")
}

// An environment that requires approval runs what its release pins, however
// it is named, and nothing it does not hold.
func TestRunVersionIn_AnEnvironmentThatRunsReleasedVersionsOnly(t *testing.T) {
	ctx := context.Background()
	sc := &script.Script{ID: "s1", Name: "api", Version: 5}
	for _, env := range []string{"", "prod"} {
		_, err := RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "prod", Last: true, ReleasedOnly: true}}, sc, env)
		require.ErrorIs(t, err, ErrNotReleased)
		require.ErrorContains(t, err, "script api does not run")
		v, err := RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "prod", Last: true, ReleasedOnly: true, Version: 3}}, sc, env)
		require.NoError(t, err)
		assert.Equal(t, 3, v, "the pinned version, whatever the script row holds")
	}
	for _, r := range []Resolver{nil, resolver{res: &Script{}}, resolver{err: ErrNoEnvironment}, resolver{res: &Script{OK: true, Last: true, Single: true}}} {
		v, err := RunVersionIn(ctx, r, sc, "")
		require.NoError(t, err)
		assert.Equal(t, 5, v)
	}
	_, err := RunVersionIn(ctx, resolver{err: errors.New("down")}, sc, "")
	require.ErrorContains(t, err, "down", "an environment that cannot be read runs nothing")
}

func TestForRun_AVersionTheEnvironmentDoesNotHold(t *testing.T) {
	ctx := context.Background()
	gated := func(pin int) Resolver {
		return resolver{res: &Script{OK: true, Environment: "prod", ReleasedOnly: true, Version: pin}}
	}
	for pin, want := range map[int]error{0: ErrNotReleased, 3: ErrNotReleased, 4: nil, 5: nil} {
		_, _, err := ForRun(ctx, gated(pin), &script.Run{ScriptID: "s1", Version: 4})
		require.ErrorIs(t, err, want, "pin %d", pin)
	}
}

func TestForRun(t *testing.T) {
	ctx := context.Background()
	run := &script.Run{ScriptID: "s1", Version: 1}
	name, vars, err := ForRun(ctx, nil, run)
	require.NoError(t, err)
	assert.Empty(t, name)
	assert.Nil(t, vars)
	name, vars, err = ForRun(ctx, resolver{res: &Script{OK: true, Environment: "prod", Variables: map[string]string{"A": "1"}}}, run)
	require.NoError(t, err)
	assert.Equal(t, "prod", name)
	assert.Equal(t, map[string]string{"A": "1"}, vars)
	name, _, err = ForRun(ctx, resolver{res: &Script{}}, run)
	require.NoError(t, err)
	assert.Empty(t, name, "a script no application holds runs in none")
	_, _, err = ForRun(ctx, resolver{err: ErrNoEnvironment}, run)
	require.ErrorIs(t, err, ErrNoEnvironment)
}

// drafts answers each script and each application its first environment.
type drafts struct {
	script, app *Script
	err         error
	asked       []string
}

func (d *drafts) ForScript(_ context.Context, id, env string) (*Script, error) {
	d.asked = append(d.asked, "script "+id+env)
	return d.script, d.err
}

func (d *drafts) ForApplication(_ context.Context, id, env string) (*Script, error) {
	d.asked = append(d.asked, "application "+id+env)
	return d.app, d.err
}

// A draft runs in the first environment of the application it names, or of the
// one holding its script, and in none outside an application (#3068).
func TestForDraft(t *testing.T) {
	ctx := context.Background()
	dev := func(v string) *Script {
		return &Script{OK: true, Environment: "dev", Variables: map[string]string{"A": v}}
	}
	for _, tc := range []struct {
		name, script, app string
		r                 *drafts
		env, value, asked string
	}{
		{"a part", "s1", "", &drafts{script: dev("part")}, "dev", "part", "script s1" + First},
		{"a script naming an application", "s1", "app_1", &drafts{app: dev("named")}, "dev", "named", "application app_1" + First},
		{"an unsaved script naming one", "", "app_1", &drafts{app: dev("named")}, "dev", "named", "application app_1" + First},
		{"a script in none", "s1", "", &drafts{script: &Script{}}, "", "", "script s1" + First},
		{"an unsaved script in none", "", "", &drafts{}, "", "", ""},
		{"an application with no environments", "", "app_1", &drafts{err: ErrNoEnvironment}, "", "", "application app_1" + First},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name, vars, err := ForDraft(ctx, tc.r, tc.script, tc.app)
			require.NoError(t, err)
			assert.Equal(t, tc.env, name)
			assert.Equal(t, tc.value, vars["A"])
			assert.Equal(t, tc.asked, strings.Join(tc.r.asked, ","))
		})
	}
	name, vars, err := ForDraft(ctx, nil, "s1", "")
	require.NoError(t, err)
	assert.Empty(t, name)
	assert.Nil(t, vars)
	_, _, err = ForDraft(ctx, &drafts{err: errors.New("down")}, "s1", "")
	require.ErrorIs(t, err, ErrRead, "a draft never runs without variables it could not read")
}

type lister struct {
	envs []Script
	err  error
}

func (l lister) EnvironmentsOf(context.Context, string) ([]Script, error) { return l.envs, l.err }
