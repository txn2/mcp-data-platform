package draftview

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptprofile"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
)

// The portal's draft response carries the functions that spent the steps
// (#3010), and [] for a draft the engine never ran.
func TestOfCarriesStepsByFunction(t *testing.T) {
	top := []scriptprofile.Function{{Name: "slow", Line: 1, Calls: 1, Steps: 900}, {Name: "fast", Line: 8, Calls: 1, Steps: 3}}
	ran := Of(&scriptdraft.Outcome{RunID: "dpx_1", Result: &scriptrun.Result{Steps: 903, StepsByFunction: top}})
	assert.Equal(t, top, ran.StepsByFunction)

	bare := Of(&scriptdraft.Outcome{RunID: "dpx_2"})
	assert.NotNil(t, bare.StepsByFunction, "an empty list is [], never null")
	assert.Empty(t, bare.StepsByFunction)
}
