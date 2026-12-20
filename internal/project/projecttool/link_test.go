package projecttool

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// TestManageProject_LinkManyThroughTheClient: one link call with items
// links each item it may, skips the one it may not with the reason, takes a
// resource folder's plain path with its scope, and unlink with items
// removes them (#3002).
func TestManageProject_LinkManyThroughTheClient(t *testing.T) {
	tool, repo := newTool(t)
	tool.Service.Items = memItems{open: map[string][]string{
		"priya@example.com": {"asset/a1", "asset/a2", "asset/a3", "resource_folder/global/reports/2026"},
	}}
	priya := project.Actor{Email: "priya@example.com"}
	cs := client(t, tool, priya)
	created, _, _ := call(t, cs, map[string]any{"command": "create", "name": "Bulk"})
	id, _ := created["id"].(string)

	items := []any{
		map[string]any{"kind": "asset", "item": "a1"},
		map[string]any{"kind": "asset", "item": "a2"},
		map[string]any{"kind": "asset", "item": "a3"},
		map[string]any{"kind": "resource_folder", "item": "reports/2026", "scope": "global"},
		map[string]any{"kind": "asset", "item": "not-yours"},
		map[string]any{"kind": "site", "item": "x", "scope": "global"},
	}
	out, text, isErr := call(t, cs, map[string]any{"command": "link", "project": id, "items": items})
	require.False(t, isErr, text)
	assert.EqualValues(t, 6, out["requested"])
	applied, _ := out["applied"].([]any)
	assert.Len(t, applied, 4)
	assert.Contains(t, text, `"item":"global/reports/2026"`)
	skipped, _ := out["skipped"].([]any)
	require.Len(t, skipped, 2)
	assert.Contains(t, text, "scope and scope_id name a resource folder")
	assert.Contains(t, text, `no asset \"not-yours\" that you can open`)
	assert.Len(t, repo.links, 4)

	_, text, isErr = call(t, cs, map[string]any{"command": "unlink", "project": id, "items": items[:4]})
	require.False(t, isErr, text)
	assert.Empty(t, repo.links)

	_, text, isErr = call(t, cs, map[string]any{"command": "link", "project": id, "kind": "asset", "items": items[:1]})
	assert.True(t, isErr)
	assert.Contains(t, text, "items replaces kind")

	_, text, isErr = call(t, cs, map[string]any{"command": "link", "project": id, "kind": "resource_folder", "item": "reports/2026", "scope": "global"})
	require.False(t, isErr, text)
	assert.Len(t, repo.links, 1)
}

func TestFolderItem(t *testing.T) {
	for _, c := range []struct {
		kind, item, scope, scopeID, want, err string
	}{
		{"asset", "a1", "", "", "a1", ""},
		{"resource_folder", "/reports/2026/", "global", "", "global/reports/2026", ""},
		{"resource_folder", "reports", "persona", "finance", "persona/finance/reports", ""},
		{"resource_folder", "reports", "global", "x", "", "takes no scope_id"},
		{"resource_folder", "reports", "persona", "", "", "scope and scope_id"},
		{"asset", "a1", "global", "", "", "name a resource folder"},
	} {
		got, err := folderItem(c.kind, c.item, c.scope, c.scopeID)
		if c.err != "" {
			assert.ErrorContains(t, err, c.err, "%+v", c)
			continue
		}
		require.NoError(t, err)
		assert.Equal(t, c.want, got)
	}
}
