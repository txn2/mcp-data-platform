package projecttool

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

type actorKey struct{}

func withActor(ctx context.Context, a project.Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

func newTool() (*Tool, *memRepo) {
	repo := newMem()
	svc := &project.Service{Repo: repo, Pages: &memPages{}, Items: memItems{open: map[string][]string{
		"priya@example.com": {"site/acme-web"},
	}}}
	return &Tool{
		Service: svc,
		Actor:   func(ctx context.Context) project.Actor { a, _ := ctx.Value(actorKey{}).(project.Actor); return a },
	}, repo
}

func client(t *testing.T, tool *Tool, actor project.Actor) *mcp.ClientSession {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "s", Version: "v0"}, nil)
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			return next(withActor(ctx, actor), method, req)
		}
	})
	tool.Register(server)
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	_, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "v0"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, args map[string]any) (out map[string]any, text string, isErr bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: ToolName, Arguments: args})
	require.NoError(t, err)
	require.Len(t, res.Content, 1)
	text = textOf(res)
	_ = json.Unmarshal([]byte(text), &out)
	return out, text, res.IsError
}

// textOf is a result's one text block, "" when it has none.
func textOf(res *mcp.CallToolResult) string {
	if res == nil || len(res.Content) == 0 {
		return ""
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		return ""
	}
	return tc.Text
}

// obj is v as a JSON object, nil when it is not one.
func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// strOf is v as a string, "" when it is not one.
func strOf(v any) string {
	s, _ := v.(string)
	return s
}

// TestManageProject_ThroughTheClient drives every command through a real
// MCP client: create, the team, fields, links, pages, relations and delete.
func TestManageProject_ThroughTheClient(t *testing.T) {
	tool, repo := newTool()
	priya := project.Actor{Email: "priya@example.com", Personas: []string{"strategist"}}
	cs := client(t, tool, priya)

	created, text, isErr := call(t, cs, map[string]any{"command": "create", "name": "Acme website", "description": "booking"})
	require.False(t, isErr, text)
	id, _ := created["id"].(string)
	require.NotEmpty(t, id)
	parent, _, _ := call(t, cs, map[string]any{"command": "create", "name": "Acme"})
	pid, _ := parent["id"].(string)

	steps := []map[string]any{
		{"command": "update", "project": id, "parent": pid, "description": "booking and the new site"},
		{"command": "set_member", "project": id, "email": "sam@example.com", "role": "member"},
		{"command": "link", "project": id, "kind": "site", "item": "acme-web"},
		{"command": "relate", "project": id, "other": pid, "label": "same client"},
		{"command": "add_page", "project": id, "title": "Requirements", "body": "## Booking"},
		{"command": "unrelate", "project": id, "other": pid},
	}
	for _, s := range steps {
		_, text, isErr := call(t, cs, s)
		require.False(t, isErr, "%v: %s", s, text)
	}
	got, _, _ := call(t, cs, map[string]any{"command": "get", "project": id})
	assert.Equal(t, "lead", got["role"])
	assert.Equal(t, "Brief", obj(got["brief"])["title"])
	items, _, _ := call(t, cs, map[string]any{"command": "items", "project": id, "kind": "site"})
	assert.Len(t, obj(items["items"])["site"], 1)
	pages, _, _ := call(t, cs, map[string]any{"command": "knowledge", "project": id})
	assert.Len(t, pages["pages"], 2)
	brief, _, _ := call(t, cs, map[string]any{"command": "read_page", "project": id})
	assert.Contains(t, brief["body"], "**Goal.**")
	list, _, _ := call(t, cs, map[string]any{"command": "list", "query": "website"})
	assert.Len(t, list["projects"], 1)
	of, _, _ := call(t, cs, map[string]any{"command": "projects_of", "kind": "site", "item": "acme-web"})
	assert.Len(t, of["projects"], 1)
	fields, _, _ := call(t, cs, map[string]any{"command": "fields"})
	assert.Empty(t, fields["fields"])

	_, text, isErr = call(t, cs, map[string]any{"command": "unlink", "project": id, "kind": "site", "item": "acme-web"})
	require.False(t, isErr, text)
	_, text, isErr = call(t, cs, map[string]any{"command": "remove_member", "project": id, "email": "sam@example.com"})
	require.False(t, isErr, text)
	_, text, isErr = call(t, cs, map[string]any{"command": "delete", "project": pid})
	assert.True(t, isErr)
	assert.Contains(t, text, "has sub-projects")
	_, text, isErr = call(t, cs, map[string]any{"command": "delete", "project": id})
	require.False(t, isErr, text)
	assert.NotContains(t, repo.projects, id)
}

func TestManageProject_Refusals(t *testing.T) {
	tool, _ := newTool()
	ctx := withActor(context.Background(), project.Actor{Email: "priya@example.com"})
	res, _, _ := tool.Handle(ctx, Input{Command: "frobnicate"})
	assert.True(t, res.IsError)
	assert.Contains(t, textOf(res), "command is one of")

	res, _, _ = tool.Handle(ctx, Input{Command: "get", Project: "prj_missing"})
	assert.Contains(t, textOf(res), `no project "prj_missing" that you are on the team of`)

	name := ""
	res, _, _ = tool.Handle(ctx, Input{Command: "create", Name: &name})
	assert.Contains(t, textOf(res), "1 to 120 characters")

	other := withActor(context.Background(), project.Actor{Email: "sam@example.com"})
	n := "P"
	created, _, _ := tool.Handle(ctx, Input{Command: "create", Name: &n})
	var p map[string]any
	_ = json.Unmarshal([]byte(textOf(created)), &p)
	_, _, _ = tool.Handle(ctx, Input{Command: "set_member", Project: strOf(p["id"]), Email: "sam@example.com", Role: "viewer"})
	res, _, _ = tool.Handle(other, Input{Command: "link", Project: strOf(p["id"]), Kind: "site", Item: "acme-web"})
	assert.Contains(t, textOf(res), "needs Member or Lead")

	tool.External = func(context.Context, string) bool { return true }
	res, _, _ = tool.Handle(ctx, Input{Command: "set_member", Project: strOf(p["id"]), Email: "dana@client.example"})
	assert.Contains(t, textOf(res), "external persona")
	assert.Contains(t, Message(assert.AnError, "x"), "could not be read or changed")
	(&Tool{}).Register(nil)
}

// TestToolNameIsThePlatformsName: the platform names manage_project among its
// own tools through pkg/persona, so a persona's rules grant or deny it; the
// two spellings are one name.
func TestToolNameIsThePlatformsName(t *testing.T) {
	if ToolName != persona.ToolManageProject {
		t.Fatalf("ToolName = %q, persona.ToolManageProject = %q", ToolName, persona.ToolManageProject)
	}
}
