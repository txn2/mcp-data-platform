package scriptprofile

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

const slowFast = `
def slow(n):
    total = 0
    for i in range(n):
        for j in range(n):
            total += i * j
    return total

def fast(n):
    return n + 1

def main():
    slow(20)
    for k in range(3):
        fast(k)

main()
`

// profiled runs src with p asked at every step, as scriptguard does for a
// draft or a test.
func profiled(t *testing.T, p *Profile, src string, opts ...func(*starlark.Thread)) error {
	t.Helper()
	th := &starlark.Thread{Name: "t"}
	Attach(th, p)
	p.Begin()
	th.SetMaxExecutionSteps(1)
	th.OnMaxSteps = func(th *starlark.Thread) {
		p.Step(th)
		th.SetMaxExecutionSteps(th.ExecutionSteps() + 1)
	}
	for _, o := range opts {
		o(th)
	}
	_, err := starlark.ExecFileOptions(&syntax.FileOptions{Recursion: true}, th, "script", src, nil)
	return err //nolint:wrapcheck // the test reads it
}

// A function's steps are its own; slow spends more than fast, and the calls
// are counted (#3010).
func TestProfile_SlowBeforeFast(t *testing.T) {
	p := New("script")
	require.NoError(t, profiled(t, p, slowFast))
	top := p.Top(TopN)
	require.GreaterOrEqual(t, len(top), 3)
	assert.Equal(t, "slow", top[0].Name)
	assert.Equal(t, uint64(1), top[0].Calls)
	assert.Equal(t, 2, top[0].Line)
	assert.Empty(t, top[0].File, "a function of the script itself names no file")
	byName := map[string]Function{}
	for _, f := range top {
		byName[f.Name] = f
	}
	assert.Equal(t, uint64(3), byName["fast"].Calls)
	assert.Equal(t, uint64(1), byName["main"].Calls)
	assert.Greater(t, top[0].Steps, byName["fast"].Steps)
	assert.Greater(t, top[0].Steps, byName["main"].Steps, "main's steps are its own, not slow's")

	assert.Len(t, p.Top(1), 1)
	summary := Summary(p.Top(2))
	assert.Contains(t, summary, "the functions that spent the most steps: slow (")
	assert.Contains(t, summary, "1 calls)")
	assert.Empty(t, Summary(nil))
}

// Recursion counts each call; a def's closures are one function.
func TestProfile_RecursionAndClosures(t *testing.T) {
	p := New("script")
	src := `
def fact(n):
    if n <= 1:
        return 1
    return n * fact(n - 1)

def outer():
    def inner(x):
        return x
    return inner(1)

fact(5)
outer()
outer()
`
	require.NoError(t, profiled(t, p, src))
	byName := map[string]Function{}
	for _, f := range p.Top(TopN) {
		byName[f.Name] = f
	}
	assert.Equal(t, uint64(5), byName["fact"].Calls)
	assert.Equal(t, uint64(2), byName["inner"].Calls, "each closure of inner is the one def")
	assert.Equal(t, uint64(2), byName["outer"].Calls)
}

// Two executions add up, and a skipped function is left out.
func TestProfile_BeginAddsUpAndSkips(t *testing.T) {
	p := New("script")
	p.Skip = func(f Function) bool { return f.Name == "main" || IsToplevel(f) }
	require.NoError(t, profiled(t, p, slowFast))
	require.NoError(t, profiled(t, p, slowFast))
	for _, f := range p.Top(TopN) {
		assert.NotEqual(t, "main", f.Name)
		assert.False(t, IsToplevel(f))
		if f.Name == "fast" {
			assert.Equal(t, uint64(6), f.Calls)
		}
	}
}

// A library function names its file.
func TestProfile_LibraryFile(t *testing.T) {
	p := New("script")
	load := func(th *starlark.Thread) {
		th.Load = func(th *starlark.Thread, module string) (starlark.StringDict, error) {
			return starlark.ExecFileOptions(&syntax.FileOptions{}, th, module, "def helper():\n    return 1\n", nil)
		}
	}
	require.NoError(t, profiled(t, p, "load(\"lib/util\", \"helper\")\nhelper()\n", load))
	var lib Function
	for _, f := range p.Top(TopN) {
		if f.Name == "helper" {
			lib = f
		}
	}
	assert.Equal(t, "lib/util", lib.File)
	assert.Contains(t, Summary([]Function{lib}), "lib/util:helper")
}

// Discount takes the inserted call's steps off the function that made it,
// never below zero.
func TestProfile_Discount(t *testing.T) {
	p := New("script")
	var stepsAtCall uint64
	discount := starlark.NewBuiltin("discount", func(th *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		Of(th).Discount(th, 1_000_000)
		stepsAtCall = th.ExecutionSteps()
		return starlark.None, nil
	})
	th := &starlark.Thread{Name: "t"}
	Attach(th, p)
	th.SetMaxExecutionSteps(1)
	th.OnMaxSteps = func(th *starlark.Thread) {
		p.Step(th)
		th.SetMaxExecutionSteps(th.ExecutionSteps() + 1)
	}
	_, err := starlark.ExecFileOptions(&syntax.FileOptions{}, th, "script", "def f():\n    discount()\n    return 1\nf()\n",
		starlark.StringDict{"discount": discount})
	require.NoError(t, err)
	require.NotZero(t, stepsAtCall)
	for _, f := range p.Top(TopN) {
		if f.Name == "f" {
			assert.Less(t, f.Steps, uint64(4), "the steps before the call were taken off")
		}
	}
	p.Discount(&starlark.Thread{}, 1) // no frames: nothing to discount
	assert.Nil(t, Of(nil))
	assert.Nil(t, Of(&starlark.Thread{}))
	Attach(nil, p)
}

// BenchmarkProfiled is what a profiled draft pays: the profile asked at every
// step.
func BenchmarkProfiled(b *testing.B) {
	src := "def work(n):\n    total = 0\n    for i in range(n):\n        for j in range(n):\n            total += i * j\n    return total\n\nwork(300)\n"
	for range b.N {
		p := New("b")
		th := &starlark.Thread{Name: "b"}
		th.SetMaxExecutionSteps(1)
		th.OnMaxSteps = func(th *starlark.Thread) {
			p.Step(th)
			th.SetMaxExecutionSteps(th.ExecutionSteps() + 1)
		}
		if _, err := starlark.ExecFileOptions(&syntax.FileOptions{}, th, "b", src, nil); err != nil {
			b.Fatal(err)
		}
	}
}

// No profile has no top functions and adds nothing to a failure.
func TestProfile_NilSpendsNothing(t *testing.T) {
	var p *Profile
	assert.Nil(t, p.Top(TopN))
	assert.Empty(t, p.Spent())
	assert.Empty(t, New("x").Spent(), "a profile that counted nothing names nothing")
}
