package projecttool

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// TestUpdatePage drives update_page through a real MCP client (#3128): a whole
// body replaces the brief, anchored edits change only their text, a stale
// base_version and a reader who cannot add pages are refused and write nothing.
func TestUpdatePage(t *testing.T) {
	tool, _ := newTool(t)
	lead := project.Actor{Email: "priya@example.com"}
	cs := client(t, tool, lead)
	created, _, _ := call(t, cs, map[string]any{"command": "create", "name": "Acme website"})
	id := strOf(created["id"])
	_, _, _ = call(t, cs, map[string]any{"command": "set_member", "project": id, "email": "vic@example.com", "role": "viewer"})

	out, text, isErr := call(t, cs, map[string]any{"command": "update_page", "project": id, "body": "## Goal\n\nShip the booking flow."})
	require.False(t, isErr, text)
	assert.Equal(t, float64(2), out["version"])
	assert.Equal(t, "priya@example.com", out["updated_by"])
	brief, _, _ := call(t, cs, map[string]any{"command": "read_page", "project": id})
	assert.Equal(t, "## Goal\n\nShip the booking flow.", brief["body"])
	pageID := strOf(brief["id"])

	out, text, isErr = call(t, cs, map[string]any{
		"command": "update_page", "project": id, "page": pageID, "base_version": 2,
		"edits": []map[string]any{{"find": "booking flow", "replace": "checkout flow"}},
	})
	require.False(t, isErr, text)
	assert.Equal(t, "## Goal\n\nShip the checkout flow.", out["body"])
	assert.Equal(t, float64(3), out["version"])

	_, text, isErr = call(t, cs, map[string]any{"command": "update_page", "project": id, "base_version": 2, "body": "stale"})
	assert.True(t, isErr)
	assert.Contains(t, text, "base_version 2 is not the page's current version 3")

	viewer := client(t, tool, project.Actor{Email: "vic@example.com"})
	_, text, isErr = call(t, viewer, map[string]any{"command": "update_page", "project": id, "body": "mine now"})
	assert.True(t, isErr)
	assert.Contains(t, text, "needs Member or Lead")

	for args, want := range map[string]string{
		`neither`: "needs body",
		`both`:    "not both",
		`nomatch`: "edit 0",
		`page`:    "has no page",
	} {
		in := map[string]any{"command": "update_page", "project": id}
		switch args {
		case "both":
			in["body"], in["edits"] = "x", []map[string]any{{"find": "Ship", "replace": "Send"}}
		case "nomatch":
			in["edits"] = []map[string]any{{"find": "not in the page", "replace": "x"}}
		case "page":
			in["page"], in["body"] = "kp_elsewhere", "x"
		}
		_, text, isErr = call(t, cs, in)
		assert.True(t, isErr, args)
		assert.Contains(t, text, want, args)
	}
	after, _, _ := call(t, cs, map[string]any{"command": "read_page", "project": id})
	assert.Equal(t, float64(3), after["version"], "no refused call wrote a version")
}
