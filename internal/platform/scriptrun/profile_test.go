package scriptrun

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptprofile"
)

const slowFastSource = `def slow(n):
    total = 0
    for i in range(n):
        for j in range(n):
            total += i * j
    return total

def fast(n):
    return n + 1

def main():
    slow(N)
    fast(1)
`

// A profiled run reports which functions spent its steps (#3010), and an
// unprofiled one reports none.
func TestRun_StepsByFunction(t *testing.T) {
	src := "N = 30\n" + slowFastSource
	result, err := Run(context.Background(), Options{Source: src, Name: "script", FireTime: fireTime, Profile: scriptprofile.New("script")})
	require.NoError(t, err)
	require.NotEmpty(t, result.StepsByFunction)
	assert.Equal(t, "slow", result.StepsByFunction[0].Name)
	assert.Equal(t, uint64(1), result.StepsByFunction[0].Calls)

	plain, err := Run(context.Background(), Options{Source: src, Name: "script", FireTime: fireTime})
	require.NoError(t, err)
	assert.Nil(t, plain.StepsByFunction, "a platform run is never profiled")
	assert.Equal(t, plain.Steps, result.Steps, "profiling changes no step count")
}

// A profiled run stopped at its step limit names the functions that spent
// the steps.
func TestRun_StepLimitNamesTheFunctions(t *testing.T) {
	src := "N = 1000\n" + slowFastSource
	_, err := Run(context.Background(), Options{Source: src, Name: "script", FireTime: fireTime, MaxSteps: 20_000, Profile: scriptprofile.New("script")})
	require.ErrorIs(t, err, ErrStepLimit)
	assert.Contains(t, err.Error(), "the functions that spent the most steps: slow (")
	assert.Contains(t, err.Error(), "move the work into SQL")

	_, err = Run(context.Background(), Options{Source: src, Name: "script", FireTime: fireTime, MaxSteps: 20_000})
	require.ErrorIs(t, err, ErrStepLimit)
	assert.NotContains(t, err.Error(), "spent the most steps")
}
