package projecttool

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projecttest"
)

// TestManageProject_LinkManyThroughTheClient: one link call with items
// links each item it may, skips the one it may not with the reason, takes a
// resource folder's plain path with its scope, and unlink with items
// removes them (#3002).
func TestManageProject_LinkManyThroughTheClient(t *testing.T) {
	tool, repo := newTool(t)
	tool.Service.Items = projecttest.Items{Open: map[string][]string{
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
	assert.Len(t, repo.LinkList, 4)

	_, text, isErr = call(t, cs, map[string]any{"command": "unlink", "project": id, "items": items[:4]})
	require.False(t, isErr, text)
	assert.Empty(t, repo.LinkList)

	_, text, isErr = call(t, cs, map[string]any{"command": "link", "project": id, "kind": "asset", "items": items[:1]})
	assert.True(t, isErr)
	assert.Contains(t, text, "items replaces kind")

	_, text, isErr = call(t, cs, map[string]any{"command": "link", "project": id, "kind": "resource_folder", "item": "reports/2026", "scope": "global"})
	require.False(t, isErr, text)
	assert.Len(t, repo.LinkList, 1)
}

// TestTheToolTakesOutByTheProjectsRule (#3323, #3326): a page from Knowledge is
// a Lead's to take out and a webhook source an administrator's, for the
// assistant as in the portal.
func TestTheToolTakesOutByTheProjectsRule(t *testing.T) {
	tool, repo := newTool(t)
	tool.Service.Items = projecttest.Items{Open: map[string][]string{
		"priya@example.com": {"knowledge_page/kp_1", "asset/a1"}, "alex@example.com": {"webhook_source/orders"},
	}}
	priya, sam := project.Actor{Email: "priya@example.com"}, project.Actor{Email: "sam@example.com"}
	lead, member := client(t, tool, priya), client(t, tool, sam)
	created, _, _ := call(t, lead, map[string]any{"command": "create", "name": "Harbor Street"})
	id, _ := created["id"].(string)
	_, text, isErr := call(t, lead, map[string]any{"command": "set_member", "project": id, "email": sam.Email, "role": "member"})
	require.False(t, isErr, text)
	for kind, item := range map[string]string{"knowledge_page": "kp_1", "asset": "a1"} {
		_, text, isErr = call(t, lead, map[string]any{"command": "link", "project": id, "kind": kind, "item": item})
		require.False(t, isErr, text)
	}
	require.NoError(t, tool.Service.Link(t.Context(), project.Actor{Email: "alex@example.com", Admin: true}, id, project.KindWebhookSource, "orders"))
	unlink := func(kind, item string) map[string]any {
		return map[string]any{"command": "unlink", "project": id, "kind": kind, "item": item}
	}

	_, text, isErr = call(t, member, unlink("knowledge_page", "kp_1"))
	assert.True(t, isErr)
	assert.Contains(t, text, "only a Lead takes a page from Knowledge out of the project")
	_, text, isErr = call(t, lead, unlink("webhook_source", "orders"))
	assert.True(t, isErr)
	assert.Contains(t, text, "only an administrator takes a webhook source out of a project")
	assert.Len(t, repo.LinkList, 3)

	_, text, isErr = call(t, member, unlink("asset", "a1"))
	assert.False(t, isErr, text)
	_, text, isErr = call(t, lead, unlink("knowledge_page", "kp_1"))
	assert.False(t, isErr, text)
	assert.Len(t, repo.LinkList, 1)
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
