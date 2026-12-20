package projecttool

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

const portalBase = "https://portal.example.com"

// TestPortalURLs is #3143 through the tool: every command that answers a
// project or a page answers where a person opens it.
func TestPortalURLs(t *testing.T) {
	tool, _ := newTool(t)
	tool.PortalBase = portalBase
	lead := project.Actor{Email: "priya@example.com"}
	cs := client(t, tool, lead)

	created, text, isErr := call(t, cs, map[string]any{"command": "create", "name": "Payments"})
	require.False(t, isErr, text)
	id := strOf(created["id"])
	projectURL := portalBase + "/portal/projects/" + id
	assert.Equal(t, projectURL, created["portal_url"])

	got, text, isErr := call(t, cs, map[string]any{"command": "get", "project": id})
	require.False(t, isErr, text)
	assert.Equal(t, projectURL, got["portal_url"])

	added, text, isErr := call(t, cs, map[string]any{"command": "add_page", "project": id, "title": "Refunds", "body": "x"})
	require.False(t, isErr, text)
	pageID := strOf(added["page_id"])
	pageURL := projectURL + "/knowledge/" + pageID
	assert.Equal(t, pageURL, added["portal_url"])

	read, text, isErr := call(t, cs, map[string]any{"command": "read_page", "project": id, "page": pageID})
	require.False(t, isErr, text)
	assert.Equal(t, pageURL, read["portal_url"])

	pages, text, isErr := call(t, cs, map[string]any{"command": "knowledge", "project": id})
	require.False(t, isErr, text)
	list, _ := pages["pages"].([]any)
	require.NotEmpty(t, list)
	for _, p := range list {
		u := strOf(obj(p)["portal_url"])
		assert.True(t, strings.HasPrefix(u, projectURL+"/knowledge/"), u)
	}
}

// TestPortalURLsAbsentWithNoPortal: a deployment with no public portal
// address answers no portal_url rather than a relative one.
func TestPortalURLsAbsentWithNoPortal(t *testing.T) {
	tool, _ := newTool(t)
	cs := client(t, tool, project.Actor{Email: "priya@example.com"})
	created, text, isErr := call(t, cs, map[string]any{"command": "create", "name": "Payments"})
	require.False(t, isErr, text)
	assert.NotContains(t, created, "portal_url")
	added, text, isErr := call(t, cs, map[string]any{"command": "add_page", "project": strOf(created["id"]), "title": "Refunds", "body": "x"})
	require.False(t, isErr, text)
	assert.NotContains(t, added, "portal_url")
}

// TestStatusAny is #3144: list takes "any" and answers active and archived
// projects; update refuses it, naming the two statuses it takes.
func TestStatusAny(t *testing.T) {
	tool, _ := newTool(t)
	cs := client(t, tool, project.Actor{Email: "priya@example.com"})
	a, _, _ := call(t, cs, map[string]any{"command": "create", "name": "Open one"})
	b, _, _ := call(t, cs, map[string]any{"command": "create", "name": "Closed one"})
	_, text, isErr := call(t, cs, map[string]any{"command": "update", "project": strOf(b["id"]), "status": "archived"})
	require.False(t, isErr, text)

	out, text, isErr := call(t, cs, map[string]any{"command": "list", "status": "any"})
	require.False(t, isErr, text)
	ids := map[string]bool{}
	projects, ok := out["projects"].([]any)
	require.True(t, ok, "%v", out["projects"])
	for _, p := range projects {
		ids[strOf(obj(p)["id"])] = true
	}
	assert.True(t, ids[strOf(a["id"])], text)
	assert.True(t, ids[strOf(b["id"])], text)

	_, text, isErr = call(t, cs, map[string]any{"command": "update", "project": strOf(a["id"]), "status": "any"})
	assert.True(t, isErr)
	assert.Contains(t, text, "active")
	assert.Contains(t, text, "archived")
}
