package appenv

import (
	"context"
	"errors"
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
	v, err = RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "prod", Last: true}}, sc, "prod")
	require.NoError(t, err)
	assert.Equal(t, 3, v, "the last environment named runs what \"\" does, released or not (#2709)")
}

// An environment that requires approval runs what its release pins, however
// it is named, and nothing it does not hold.
func TestRunVersionIn_AnEnvironmentThatRequiresApproval(t *testing.T) {
	ctx := context.Background()
	sc := &script.Script{ID: "s1", Name: "api", Version: 5}
	for _, env := range []string{"", "prod"} {
		_, err := RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "prod", Last: true, RequiresApproval: true}}, sc, env)
		require.ErrorIs(t, err, ErrNotReleased)
		require.ErrorContains(t, err, "script api does not run")
		v, err := RunVersionIn(ctx, resolver{res: &Script{OK: true, Environment: "prod", Last: true, RequiresApproval: true, Version: 3}}, sc, env)
		require.NoError(t, err)
		assert.Equal(t, 3, v, "the pinned version, whatever the script row holds")
	}
	for _, r := range []Resolver{nil, resolver{res: &Script{}}, resolver{err: ErrNoEnvironment}, resolver{res: &Script{OK: true, Last: true}}} {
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
		return resolver{res: &Script{OK: true, Environment: "prod", RequiresApproval: true, Version: pin}}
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
