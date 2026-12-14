package scriptdraft

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/toolwrite/livewrite"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptprofile"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// A draft reports the functions that spent its steps, most first (#3010).
func TestRun_ReportsStepsByFunction(t *testing.T) {
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
		Source: `def slow(n):
    total = 0
    for i in range(n):
        for j in range(n):
            total += i * j
    return total

def fast(n):
    return n + 1

def main():
    slow(30)
    fast(1)
`,
		Name: "steps", Identity: jane,
	})
	require.NoError(t, err)
	require.NotNil(t, outcome.Result)
	require.NotEmpty(t, outcome.Result.StepsByFunction)
	assert.Equal(t, "slow", outcome.Result.StepsByFunction[0].Name)

	report := Report(&script.Script{Name: "steps"}, outcome)
	byFunction, ok := report["steps_by_function"].([]scriptprofile.Function)
	require.True(t, ok)
	assert.Equal(t, "slow", byFunction[0].Name)
	assert.Positive(t, report["steps"])
}
