package scriptlint

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// calling is the clean script with one more statement in main().
func calling(stmt string) string {
	return strings.Replace(clean, "    platform.save_state(", "    "+stmt+"\n    platform.save_state(", 1)
}

func TestCheck_ACallNoRunMayMakeIsRefused(t *testing.T) {
	for _, c := range []struct{ call, says string }{
		{`platform.call("manage_script", {"command": "handler_disable", "name": "x"})`, "manage_script handler_disable"},
		{`platform.call(tool = "manage_script", args = {"command": "state", "state_action": "clear"})`, "manage_script state clear"},
		{`platform.call("run_script", {"name": "x"})`, "run_script"},
		{`platform.call("run_script", dict(name = "x"))`, "run_script"},
		{`platform.call("manage_application", {"command": "release"})`, "manage_application release"},
		{`platform.call("manage_approval", {"command": "decide"})`, "manage_approval decide"},
		{`platform.call("manage_site", {"command": "promote"})`, "manage_site promote"},
	} {
		res := Check(calling(c.call))
		require.Len(t, res.Refused, 1, c.call)
		assert.Equal(t, RuleRunRefused, res.Refused[0].Rule)
		assert.Equal(t, 18, res.Refused[0].Line)
		assert.Contains(t, res.Refused[0].Message, c.says)
	}
	outbox := Check(calling(`platform.call("run_script", {"name": "x"})`)).Refused[0].Hint
	assert.Contains(t, outbox, "outbox table")
	assert.Contains(t, outbox, "webhook handler")

	for _, call := range []string{
		`platform.call("manage_script", {"command": "get", "name": "x"})`,
		`platform.call("manage_script", {"command": "list"})`,
		`platform.call("manage_script", {"command": "handler_list", "name": "x"})`,
		`platform.call("manage_script", {"command": "state", "name": "x"})`,
		`platform.call("manage_script", {"command": run.params["command"]})`,
		`platform.call(run.params["tool"], {"command": "handler_disable"})`,
	} {
		assert.Empty(t, Check(calling(call)).Refused, call)
	}
}

func TestCheckEdit_HoldsAnEditToTheCallsItAdds(t *testing.T) {
	disable := `platform.call("manage_script", {"command": "handler_disable", "name": "x"})`
	saved := calling(disable)
	res := CheckEdit(strings.Replace(saved, "    platform.save_state(", "    print(1)\n    platform.save_state(", 1), saved)
	assert.Empty(t, res.Refused)
	require.Len(t, res.Warnings, 1)
	assert.Equal(t, RuleRunRefused, res.Warnings[0].Rule)

	assert.Len(t, CheckEdit(calling(disable+"\n    "+disable), saved).Refused, 1, "a second call is the edit's")
	assert.Len(t, CheckEdit(calling(`platform.call("run_script", {})`), saved).Refused, 1, "another call is the edit's")
}

func TestRunRefused_ReadsCallsAndDeclaredAnswers(t *testing.T) {
	src := clean + `
def test_other():
    testing.answer("manage_script", {"command": "handler_set"}, {"ok": True})
    testing.answers("run_script", {}, [{"ok": True}])
`
	assert.Equal(t, map[string]int{"manage_script handler_set": 0, "run_script": 0}, RunRefused(src))
	assert.Equal(t, map[string]int{"run_script": 1}, RunRefused(calling(`platform.call("run_script")`)))
	assert.Empty(t, RunRefused("def ("))
}
