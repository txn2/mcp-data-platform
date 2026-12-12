package scriptguard

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

// An observed run is asked at every step and still stops at its limit
// (#3010); an unobserved one is asked only at checkpoints.
func TestPaceSteps_Observed(t *testing.T) {
	src := "def f():\n    t = 0\n    for i in range(2000):\n        t += i\n    return t\n\nf()\n"
	run := func(observe bool, limit uint64) (seen int, steps uint64, overs int, err error) {
		th := &starlark.Thread{Name: "o"}
		m := NewMeter(1 << 30)
		Attach(th, m)
		if observe {
			m.ObserveSteps(func(*starlark.Thread) { seen++ })
		}
		m.PaceSteps(th, limit, func(th *starlark.Thread) {
			overs++
			th.Cancel("over")
		})
		_, err = starlark.ExecFileOptions(&syntax.FileOptions{}, th, "o", src, nil)
		return seen, th.ExecutionSteps(), overs, err
	}
	seen, steps, overs, err := run(true, 1<<40)
	require.NoError(t, err)
	assert.Zero(t, overs)
	assert.InDelta(t, float64(steps), float64(seen), 2, "the observer is asked at every step")

	_, plainSteps, _, err := run(false, 1<<40)
	require.NoError(t, err)
	assert.Equal(t, plainSteps, steps, "observing changes no step count")

	seen, _, overs, err = run(true, 500)
	require.Error(t, err)
	assert.Equal(t, 1, overs, "the limit is still the limit")
	assert.GreaterOrEqual(t, seen, 499)
}
