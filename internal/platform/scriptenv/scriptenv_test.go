package scriptenv

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

func run(t *testing.T, src string, env starlark.StringDict) starlark.Value {
	t.Helper()
	globals, err := starlark.ExecFileOptions(&syntax.FileOptions{}, &starlark.Thread{}, "t.star", src, env)
	require.NoError(t, err)
	return globals["out"]
}

// platform.env and platform.environment read the run's environment (#2696).
func TestEnvAndEnvironment(t *testing.T) {
	env := starlark.StringDict{
		"env":         Env(map[string]string{"API_BASE": "https://x.example.com"}, nil),
		"environment": Environment("dev", nil),
	}
	assert.Equal(t, starlark.String("https://x.example.com"), run(t, `out = env("API_BASE")`, env))
	assert.Equal(t, starlark.None, run(t, `out = env("MISSING")`, env))
	assert.Equal(t, starlark.String("fallback"), run(t, `out = env("MISSING", default="fallback")`, env))
	assert.Equal(t, starlark.String("dev"), run(t, `out = environment()`, env))

	none := starlark.StringDict{"env": Env(nil, nil), "environment": Environment("", nil)}
	assert.Equal(t, starlark.None, run(t, `out = environment()`, none))
	assert.Equal(t, starlark.None, run(t, `out = env("A")`, none))

	_, err := starlark.ExecFileOptions(&syntax.FileOptions{}, &starlark.Thread{}, "t.star", `env()`, env)
	require.ErrorContains(t, err, "platform.env")
	_, err = starlark.ExecFileOptions(&syntax.FileOptions{}, &starlark.Thread{}, "t.star", `environment(1)`, env)
	require.ErrorContains(t, err, "platform.environment")
}

// What a test sets replaces the run's own from the next call on: the whole set
// of variables, and the environment's name (#3077).
func TestAnOverrideIsReadAtEachCall(t *testing.T) {
	set := &Override{}
	env := starlark.StringDict{
		"env":         Env(map[string]string{"MUTED": "no", "REGION": "east"}, set),
		"environment": Environment("dev", set),
	}
	assert.Equal(t, starlark.String("no"), run(t, `out = env("MUTED")`, env))
	assert.Equal(t, starlark.String("dev"), run(t, `out = environment()`, env))
	prod, blank := "prod", ""
	set.Variables, set.Environment = map[string]string{"MUTED": "yes"}, &prod
	assert.Equal(t, starlark.String("yes"), run(t, `out = env("MUTED")`, env))
	assert.Equal(t, starlark.None, run(t, `out = env("REGION")`, env), "the whole set is replaced")
	assert.Equal(t, starlark.String("prod"), run(t, `out = environment()`, env))
	set.Environment = &blank
	assert.Equal(t, starlark.None, run(t, `out = environment()`, env))
}
