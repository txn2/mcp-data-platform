package runrefusal

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReason(t *testing.T) {
	cmd := func(c string) map[string]any { return map[string]any{"command": c} }
	for _, c := range []struct {
		tool  string
		args  map[string]any
		named string
	}{
		{RunScript, nil, "run_script"},
		{ManageChat, cmd("list"), "manage_chat"},
		{ManageScript, cmd("create"), "manage_script create"},
		{ManageScript, cmd("run_draft"), "manage_script run_draft"},
		{ManageScript, map[string]any{"command": "state", "state_action": "set"}, "manage_script state set"},
		{ManageSite, cmd("promote"), "manage_site promote"},
		{ManageSite, cmd("a_command_added_later"), "manage_site a_command_added_later"},
		{ManageApplication, cmd("release"), "manage_application release"},
		{ManageApproval, cmd("decide"), "manage_approval decide"},
	} {
		why := Reason(c.tool, c.args)
		assert.Contains(t, why, "cannot be called from inside a script run", c.named)
		assert.Equal(t, c.named, Named(why))
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"trino_query", nil},
		{ManageScript, nil},
		{ManageScript, cmd("get")},
		{ManageScript, cmd("state")},
		{ManageScript, map[string]any{"command": "state", "state_action": "get"}},
		{ManageSite, cmd("publish")},
		{ManageSite, cmd("export")},
		{ManageApplication, cmd("list")},
		{ManageApproval, map[string]any{"command": 4}},
	} {
		assert.Empty(t, Reason(c.tool, c.args), "%s %v", c.tool, c.args)
	}
}

// TestReason_NamesTheCommandsARunMayUse holds #3744: a command that changes
// nothing people are served is not refused with the reason of a release, but
// with the commands a run may use.
func TestReason_NamesTheCommandsARunMayUse(t *testing.T) {
	const released = "an automation never releases"
	for _, moves := range []string{"promote", "rollback", "release_branch", "set_environment", "remove_environment", "add_domain", "set_domain", "remove_domain", "update", "delete"} {
		assert.Contains(t, Command(ManageSite, moves), released, moves)
	}
	for _, moves := range []string{"release", "rollback", "promote", "import"} {
		assert.Contains(t, Command(ManageApplication, moves), released, moves)
	}
	for _, other := range []string{"capture", "typecheck", "grant", "a_command_added_later"} {
		why := Command(ManageSite, other)
		assert.NotContains(t, why, released, other)
		assert.Contains(t, why, "a run may use only these commands of manage_site: get, list, releases,", other)
		assert.Contains(t, why, "publish", other)
		assert.Contains(t, why, "export", other)
	}
	assert.Equal(t, "manage_application export cannot be called from inside a script run: a run may use only these commands of manage_application: get, list, releases, identity_providers, sessions.",
		Command(ManageApplication, "export"))
	assert.Contains(t, Command(ManageApproval, "submit"), "never asks for or decides an approval")
}

func TestStartAnotherIsSaidWhereARunIsRefusedStartingOne(t *testing.T) {
	assert.Contains(t, Reason(RunScript, nil), StartAnother)
	assert.Contains(t, Command(ManageScript, "run_draft"), StartAnother)
	assert.Contains(t, Command(ManageScript, "handler_enable"), StartAnother)
}
