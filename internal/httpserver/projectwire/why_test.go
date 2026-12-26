package projectwire

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/runstate"
)

// The timeline of a project tells somebody who may not read the error of a run
// that there is one, and who can read it. It never repeats the error.
func TestWhyARunFailed(t *testing.T) {
	const failed, only = "KeyError: 'kim@example.com'", "only an administrator can read it"
	member, admin := why(false, runstate.TriggerWatch, runstate.CauseMemory, failed), why(true, runstate.TriggerWatch, runstate.CauseMemory, failed)
	assert.Contains(t, member, "It needed more memory than it may use.")
	assert.Contains(t, member, only)
	assert.Equal(t, "It needed more memory than it may use.", admin)
	assert.Equal(t, admin, why(false, "schedule", runstate.CauseMemory, failed), "everyone reads the error of a scheduled run")
	assert.NotContains(t, member+admin, "kim@example.com")
}
