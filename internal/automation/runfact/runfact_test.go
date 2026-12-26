package runfact

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/runstate"
)

const trace = "Traceback (most recent call last):\n  weekly:18:5: in main\n  weekly:7:12: in totals\nError: key \"email\" is missing\n"

func TestOf(t *testing.T) {
	got := Of("", trace)
	assert.Equal(t, Failure{
		Cause: "script", Message: `key "email" is missing`, Line: 7, Reason: "The code stopped at line 7.",
		Advice: "One run can fail because of its data, and the next one can work. If it fails again at the same line, the code needs a correction.",
	}, got)

	up := Of(runstate.CauseUpstream, trace)
	assert.Zero(t, up.Line, "the code did not fail")
	assert.Equal(t, "A service did not respond.", up.Reason)

	assert.Equal(t, "It did not run: the script was disabled after this run was queued",
		Of(runstate.CauseRefused, "the script was disabled after this run was queued").Reason)
	for _, cause := range []string{
		runstate.CauseTransient, runstate.CauseMemory, runstate.CauseWorkerLost, runstate.CausePlatform, runstate.CauseStateConflict,
	} {
		f := Of(cause, "x")
		assert.NotEmpty(t, f.Reason, cause)
		assert.NotEmpty(t, f.Advice, cause)
	}
}

func TestMessage(t *testing.T) {
	assert.Empty(t, Message("\n"))
	assert.Equal(t, "boom", Message("boom"))
	assert.Equal(t, "the file has no rows", Message("Traceback\n  a:4:9: in main\nError in fail: fail: the file has no rows"))
	assert.Equal(t, "platform.query: no answer", Message("Error in query: platform.query: no answer"))
	assert.Equal(t, `key "region" not in dict`, Message(`Error: key "region" not in dict`))
	assert.Len(t, []rune(Message(strings.Repeat("ä", 600))), 500)
	assert.Zero(t, Line("boom"))
}

// The error of a run that a watch or an integration started is for an
// administrator; of any other run it is for everyone. The kind of the failure
// and the line of the code are everyone's.
func TestFor(t *testing.T) {
	for _, trigger := range []string{runstate.TriggerWatch, runstate.TriggerIntegration} {
		got := For(false, trigger, runstate.CauseRefused, "guest 4711 was refused")
		assert.True(t, got.Withheld)
		assert.Equal(t, runstate.CauseRefused, got.Cause)
		assert.Equal(t, "It did not run.", got.Reason)
		assert.Contains(t, got.Advice, "only an administrator can read it")
		assert.Empty(t, got.Message)
		assert.NotContains(t, got.Reason+got.Advice, "4711")
		code := For(false, trigger, "", trace)
		assert.Equal(t, Line(trace), code.Line)
		assert.NotZero(t, code.Line)
		assert.Empty(t, code.Message)
		assert.NotContains(t, code.Reason+code.Advice, Message(trace))
		assert.Equal(t, Of("", trace), For(true, trigger, "", trace))
	}
	assert.Equal(t, Of("", trace), For(false, "schedule", "", trace))
}
