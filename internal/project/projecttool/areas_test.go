package projecttool

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/projecttool/viaportal"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtool"
)

// asBefore is what a client loaded for the tool in v1.201.0: its description
// and its schema, in characters (#3742).
const asBefore = 28299

// TestTheToolIsNoLongerThanItWas: a command or an argument that is added makes
// room for itself.
func TestTheToolIsNoLongerThanItWas(t *testing.T) {
	raw, err := json.Marshal(schema())
	require.NoError(t, err)
	assert.LessOrEqual(t, len(description)+len(raw), asBefore, "description %d, schema %d", len(description), len(raw))
}

// TestTheListsAgree: every argument a command takes is in the schema, every
// one in the schema is of a command, and every example is a call the schema
// takes with what the command needs.
func TestTheListsAgree(t *testing.T) {
	props := object(schema()["properties"])
	assert.Len(t, props, len(arguments)+1, "an argument stands in the list twice")
	seen := map[string]bool{}
	for _, a := range areas {
		assert.NotEmpty(t, a.says, a.name)
		for _, c := range a.commands {
			assert.False(t, seen[c.name], "%s is in two areas", c.name)
			seen[c.name] = true
			assert.NotEmpty(t, c.does, c.name)
			assert.NotEmpty(t, c.who, c.name)
			var call map[string]any
			require.NoError(t, json.Unmarshal(c.call(), &call), "%s: %s", c.name, c.call())
			assert.Equal(t, c.name, call["command"])
			names := []string{"command"}
			for _, n := range c.takes() {
				names = append(names, n.name)
				assert.Contains(t, props, n.name, "%s takes %s", c.name, n.name)
				if n.required {
					assert.Contains(t, call, n.name, "the example of %s", c.name)
				}
			}
			for k := range call {
				assert.Contains(t, names, k, "the example of %s", c.name)
			}
		}
	}
	for _, a := range arguments {
		if a.name != argAbout {
			assert.NotEmpty(t, takenBy(a.name), "no command takes %s", a.name)
		}
	}
}

// TestEveryCommandIsServed: a command of the list has a handler, and a handler
// is in the list.
func TestEveryCommandIsServed(t *testing.T) {
	tool, _ := workTool(t)
	tool.Logs, tool.Via = &logtool.Tool{}, &viaportal.Commands{}
	served := tool.handlers()
	for _, c := range Commands {
		if c != CmdHelp && served[c] == nil {
			t.Errorf("nothing serves %s", c)
		}
	}
	for c := range served {
		assert.Contains(t, Commands, c)
	}
}

// TestHelpAnswersOnlyWhatWasAsked: a command, an area, or the areas.
func TestHelpAnswersOnlyWhatWasAsked(t *testing.T) {
	tool, _ := newTool(t)
	ask := func(about string) (string, bool) {
		res, _, err := tool.Handle(t.Context(), Input{Command: CmdHelp, About: about})
		require.NoError(t, err)
		return textOf(res), res.IsError
	}
	text, isErr := ask(viaportal.CmdCommentAdd)
	require.False(t, isErr, text)
	var one CommandHelp
	require.NoError(t, json.Unmarshal([]byte(text), &one))
	assert.Equal(t, viaportal.CmdCommentAdd, one.Command)
	assert.Equal(t, "comments", one.Area)
	assert.NotEmpty(t, one.Who)
	i := slices.IndexFunc(one.Arguments, func(a ArgumentHelp) bool { return a.Name == "attachments" })
	require.GreaterOrEqual(t, i, 0)
	assert.Contains(t, one.Arguments[i].About, "manage_resource", "help tells more than the schema does")
	assert.JSONEq(t, `{"command": "comment_add", "ref": "WEB-42", "body": "@omar@example.com the form needs a phone number"}`, string(one.Example))
	assert.NotContains(t, text, CmdArchive)

	text, isErr = ask("Logbooks")
	require.False(t, isErr, text)
	var of AreaHelp
	require.NoError(t, json.Unmarshal([]byte(text), &of))
	assert.Equal(t, "logbooks", of.Area)
	assert.NotContains(t, text, CmdSetKey)

	text, isErr = ask("")
	require.False(t, isErr, text)
	for _, c := range Commands {
		if c != CmdHelp {
			assert.Contains(t, text, `"`+c+`"`)
		}
	}
	text, isErr = ask("sites")
	assert.True(t, isErr)
	assert.Contains(t, text, "linked work")
}
