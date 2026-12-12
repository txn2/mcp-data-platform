package scripttest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stepsSource = `def slow(n):
    """Every pair."""
    total = 0
    for i in range(n):
        for j in range(n):
            total += i * j
    return total

def fast(n):
    """One step."""
    return n + 1

def main():
    """Both."""
    platform.result({"slow": slow(40), "fast": fast(1)})

def test_both():
    """Both run."""
    main()
    assert.eq(testing.outputs().result["fast"], 2)

def test_bounded():
    """slow stays under its bound."""
    main()
    assert.lt(testing.steps(), 100000)
    assert.true(testing.steps() > 0)

def test_too_slow():
    """A bound slow passes."""
    main()
    assert.lt(testing.steps(), 100)
`

// A test run reports each test's steps and the functions that spent the most
// across the tests, the tests left out (#3010); a test bounds its own steps.
func TestStepsPerTestAndFunction(t *testing.T) {
	report, err := Run(context.Background(), Request{Source: stepsSource, Name: "weekly"})
	require.NoError(t, err)
	require.Len(t, report.Tests, 3)
	byName := map[string]Result{}
	for _, r := range report.Tests {
		byName[r.Name] = r
	}
	assert.True(t, byName["test_both"].Passed, byName["test_both"].Failure)
	assert.True(t, byName["test_bounded"].Passed, byName["test_bounded"].Failure)
	assert.Positive(t, byName["test_both"].Steps)
	assert.False(t, byName["test_too_slow"].Passed)
	assert.Contains(t, byName["test_too_slow"].Failure, "assert.lt: ")
	assert.Contains(t, byName["test_too_slow"].Failure, "is not less than 100")

	require.NotEmpty(t, report.StepsByFunction)
	assert.Equal(t, "slow", report.StepsByFunction[0].Name)
	assert.Equal(t, uint64(3), report.StepsByFunction[0].Calls, "one call in each test")
	for _, f := range report.StepsByFunction {
		assert.NotContains(t, []string{"test_both", "test_bounded", "test_too_slow", "<toplevel>"}, f.Name)
	}
}

// The steps a test reports are the script's own: the coverage
// instrumentation's are taken off, so they match an uninstrumented draft's
// count of the same work closely.
func TestStepsLeaveOutCoverage(t *testing.T) {
	c := stepsFrom(nil)
	assert.Equal(t, uint64(10), c.of(10), "no coverage, nothing taken off")
	report, err := Run(context.Background(), Request{Source: `def main():
    """Nothing."""
    x = 1
    return x

def test_steps():
    """Small."""
    main()
    assert.lt(testing.steps(), 40)
`, Name: "weekly"})
	require.NoError(t, err)
	require.Len(t, report.Tests, 1)
	assert.True(t, report.Tests[0].Passed, report.Tests[0].Failure)
	assert.Less(t, report.Tests[0].Steps, uint64(40))
}

// testing.steps takes no argument, and assert.lt refuses values it cannot
// order.
func TestStepsAndLtRefuseBadArguments(t *testing.T) {
	report, err := Run(context.Background(), Request{Source: `def main():
    """Nothing."""
    return 1

def test_bad_steps():
    """An argument."""
    main()
    assert.lt(testing.steps(1), 40)

def test_bad_lt():
    """Unordered."""
    main()
    assert.lt(testing.steps(), "x")
`, Name: "weekly"})
	require.NoError(t, err)
	require.Len(t, report.Tests, 2)
	assert.Contains(t, report.Tests[0].Failure, "testing.steps")
	assert.Contains(t, report.Tests[1].Failure, "assert.lt")
}
