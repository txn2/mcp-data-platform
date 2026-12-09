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
		{ManageApplication, cmd("list")},
		{ManageApproval, map[string]any{"command": 4}},
	} {
		assert.Empty(t, Reason(c.tool, c.args), "%s %v", c.tool, c.args)
	}
}

func TestStartAnotherIsSaidWhereARunIsRefusedStartingOne(t *testing.T) {
	assert.Contains(t, Reason(RunScript, nil), StartAnother)
	assert.Contains(t, Command(ManageScript, "run_draft"), StartAnother)
	assert.Contains(t, Command(ManageScript, "handler_enable"), StartAnother)
}
