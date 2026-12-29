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

// TestCheck_ACallNoLongerTakenIsRefused holds #3692: a save is refused a call a
// tool stopped taking, with the call that replaces it, also in a script that
// made it before.
func TestCheck_ACallNoLongerTakenIsRefused(t *testing.T) {
	for call, want := range map[string]string{
		`platform.call("manage_asset", {"action": "patch", "asset_id": "mcp:site:docs/dev/a.html", "edits": []})`:    "manage_site command=patch with site=docs, environment=dev, path=a.html",
		`platform.call("manage_asset", {"action": "get_content", "asset_id": "mcp:site:" + run.params["site"]})`:     "manage_site command=get_content with site, environment and path",
		`platform.call("manage_asset", {"action": "patch", "asset_id": ("mcp:resource:%s" % run.params["id"])})`:     "manage_resource action=patch",
		`platform.call("manage_asset", args = {"action": "locate", "asset_id": "mcp:site:{}/dev".format("docs")})`:   "manage_site command=locate",
		`platform.call("manage_asset", {"action": "patch", "asset_id": run.params["id"], "path_pattern": "*.html"})`: "path_pattern",
		"ref = \"mcp:resource:r1\"\n    platform.call(\"manage_asset\", {\"action\": \"stats\", \"asset_id\": ref})": "manage_resource action=stats with reference=mcp:resource:r1",
	} {
		saved := calling(call)
		res := CheckEdit(saved, saved)
		require.Len(t, res.Refused, 1, call)
		assert.Equal(t, RuleRetiredCall, res.Refused[0].Rule)
		assert.Contains(t, res.Refused[0].Hint, want, call)
	}
	for _, call := range []string{
		`platform.call("manage_asset", {"action": "patch", "asset_id": "mcp:asset:a1", "edits": []})`,
		`platform.call("manage_asset", {"action": "patch", "asset_id": run.params["id"], "edits": []})`,
		`platform.call("manage_asset", {"action": "patch", "asset_id": run.params["prefix"] + "x"})`,
		`platform.call("manage_asset", dict(action = "list"))`,
		`platform.call("manage_site", {"command": "patch", "site": "docs", "path_pattern": "*.html"})`,
		`platform.call("manage_resource", {"action": "patch", "reference": "mcp:resource:r1"})`,
	} {
		assert.Empty(t, Check(calling(call)).Refused, call)
	}
}
