package personarun

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRefused(t *testing.T) {
	for name, c := range map[string]struct {
		tool string
		args map[string]any
		want string
	}{
		"a query":                         {"trino_query", map[string]any{"connection": "sales"}, ""},
		"a tool of a connected server":    {"crm__delete_note", nil, ""},
		"an automation":                   {"run_script", nil, whyAutomation},
		"reading an automation":           {"manage_script", map[string]any{"command": "get"}, ""},
		"the help of a tool":              {"manage_site", map[string]any{"command": "Help"}, ""},
		"a draft":                         {"manage_script", map[string]any{"command": "run_draft"}, whyAutomation},
		"the endpoint of an automation":   {"manage_script", map[string]any{"command": "handler_call"}, whyAutomation},
		"releasing an application":        {"manage_application", map[string]any{"command": "release"}, whyApp},
		"publishing a site":               {"manage_site", map[string]any{"command": "publish"}, whySite},
		"a picture of a site":             {"manage_site", map[string]any{"command": "capture"}, whySite},
		"an approval":                     {"manage_approval", map[string]any{"command": "decide"}, whyApproval},
		"asking for an approval":          {"manage_approval", map[string]any{"command": "submit"}, ""},
		"no command":                      {"manage_script", nil, whyAutomation},
		"no command where one may be out": {"memory_manage", nil, ""},
		"a command nobody knows":          {"manage_prompt", map[string]any{"command": "launch"}, whyUnknown},
		"a command that is not a text":    {"memory_manage", map[string]any{"command": []any{"list"}}, whyUnknown},
		"a command with a space":          {"manage_site", map[string]any{"command": "list "}, whySite},
		"a tool nobody knows":             {"launch", nil, whyUnknown},
		"the platform's own connection":   {"api_invoke_endpoint", map[string]any{"connection": "platform-admin"}, whyPlatform},
		"the same written otherwise":      {"api_export", map[string]any{"connection": " Platform-Admin"}, whyPlatform},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, c.want, Refused(c.tool, c.args)) })
	}
}

func TestStartsOthers(t *testing.T) {
	assert.True(t, StartsOthers("api_invoke_endpoint", nil), "an automation can watch the connection")
	assert.True(t, StartsOthers("crm__delete_note", nil))
	assert.True(t, StartsOthers("manage_asset", map[string]any{"action": "patch"}), "an automation can wait for the file")
	assert.True(t, StartsOthers("manage_site", map[string]any{"command": "publish"}))
	assert.True(t, StartsOthers("launch", nil), "nothing is promised about a tool nobody knows")
	assert.False(t, StartsOthers("manage_asset", map[string]any{"action": "list"}))
	assert.False(t, StartsOthers("search", nil))
}

func TestLimitsOf(t *testing.T) {
	assert.Equal(t, Limits{Never: true, Refused: []string{}, Why: whyAutomation}, LimitsOf("run_script"))
	assert.Equal(t, Limits{Argument: "command", Refused: []string{"decide"}, Why: whyApproval}, LimitsOf("manage_approval"))
	assert.Equal(t, Limits{Refused: []string{}}, LimitsOf("trino_query"))
	assert.True(t, LimitsOf("launch").Never)
}

func TestMissing(t *testing.T) {
	schema := func(arg string, values ...string) func(string) ([]string, bool) {
		return func(asked string) ([]string, bool) { return values, asked == arg }
	}
	assert.Empty(t, Missing("search", schema("")))
	assert.Empty(t, Missing("notify", schema("action", "list", "send")))
	assert.Equal(t, []string{"notify action=launch is not in the list"}, Missing("notify", schema("action", "list", "launch")))
	assert.Equal(t, []string{"launch is not in the list"}, Missing("launch", schema("")))
	assert.Len(t, Missing("search", schema("command", "launch")), 1, "a tool that got commands")
}

// Each command is decided once.
func TestNoCommandIsListedTwice(t *testing.T) {
	for name, r := range tools {
		seen := map[string]bool{}
		for _, of := range [][]string{r.only, r.starts, r.never} {
			for _, command := range of {
				assert.False(t, seen[command], "%s %s", name, command)
				seen[command] = true
			}
		}
	}
}
