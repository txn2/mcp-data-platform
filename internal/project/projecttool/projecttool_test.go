package projecttool

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projecttest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

type actorKey struct{}

// byRole is the project rule attributes follow.
type byRole struct{ svc *project.Service }

func (r byRole) Levels(ctx context.Context, who attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	return r.svc.AttributeLevels(ctx, project.Actor(who), ids)
}

func (r byRole) Every(ctx context.Context, _ string) ([]string, error) { return r.svc.EveryID(ctx) }

func withActor(ctx context.Context, a project.Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

func actorFrom(ctx context.Context) project.Actor {
	a, _ := ctx.Value(actorKey{}).(project.Actor)
	return a
}

func newTool(t *testing.T) (*Tool, *projecttest.Repo) {
	t.Helper()
	svc, repo := projecttest.Service(map[string][]string{"priya@example.com": {"site/acme-web"}})
	svc.Attributes, _ = attributetest.Service(t, byRole{svc})
	return &Tool{
		Service: svc,
		Actor:   actorFrom,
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
// MCP client: create, the team, links, pages, relations and delete.
func TestManageProject_ThroughTheClient(t *testing.T) {
	tool, repo := newTool(t)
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
	assert.Equal(t, fmt.Sprintf("About %s", got["name"]), obj(got["brief"])["title"])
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
	groups, _, _ := call(t, cs, map[string]any{"command": "attributes"})
	assert.Len(t, groups["groups"], 2)

	_, text, isErr = call(t, cs, map[string]any{"command": "unlink", "project": id, "kind": "site", "item": "acme-web"})
	require.False(t, isErr, text)
	_, text, isErr = call(t, cs, map[string]any{"command": "remove_member", "project": id, "email": "sam@example.com"})
	require.False(t, isErr, text)
	_, text, isErr = call(t, cs, map[string]any{"command": "delete", "project": pid})
	assert.True(t, isErr)
	assert.Contains(t, text, "has sub-projects")
	_, text, isErr = call(t, cs, map[string]any{"command": "delete", "project": id})
	require.False(t, isErr, text)
	assert.NotContains(t, repo.Projects, id)
}

func TestManageProject_Refusals(t *testing.T) {
	tool, _ := newTool(t)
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

// managersRate is the amount only a project's managers see. It is matched as a
// whole number, since the digits also turn up inside a random id.
var managersRate = regexp.MustCompile(`\b185\b`)

// TestManageProject_Attributes sets and reads a project's attributes in every
// form the argument takes, and lists projects by them; a Member reads and
// filters on no managers-only one, in no message either.
func TestManageProject_Attributes(t *testing.T) {
	tool, _ := newTool(t)
	lead := client(t, tool, project.Actor{Email: "priya@example.com"})
	member := client(t, tool, project.Actor{Email: "sam@example.com"})
	created, text, isErr := call(t, lead, map[string]any{
		"command": "create", "name": "Acme", "add_group": "client-project",
		"attributes": map[string]any{"client-project": map[string]any{"billing-code": "ACME-2041", "rate": map[string]any{"amount": 185, "currency": "USD"}}},
	})
	require.False(t, isErr, text)
	id := strOf(created["id"])
	_, text, isErr = call(t, lead, map[string]any{"command": "set_member", "project": id, "email": "sam@example.com", "role": "member"})
	require.False(t, isErr, text)

	for what, attributes := range map[string]any{
		"one value":           map[string]any{"client-project": map[string]any{"start": "2026-11-03"}},
		"several":             map[string]any{"client-project": map[string]any{"email": []any{"a@example.com", "b@example.com"}}},
		"a labeled entry":     map[string]any{"client-project": map[string]any{"phone-numbers": map[string]any{"value": "+12125550134", "label": "Mobile"}}},
		"a string of JSON":    `{"client-project": {"service-level": "Prio"}}`,
		"a number and a flag": map[string]any{"project-details": map[string]any{"seats": 12, "public": true}},
	} {
		_, text, isErr := call(t, member, map[string]any{"command": "update", "project": id, "attributes": attributes})
		require.False(t, isErr, "%s: %s", what, text)
	}
	_, seen, _ := call(t, member, map[string]any{"command": "get", "project": id})
	for _, want := range []string{"ACME-2041", "2026-11-03", "b@example.com", "Mobile", "Priority", "12 people"} {
		assert.Contains(t, seen, want)
	}
	assert.NotRegexp(t, managersRate, seen)
	assert.NotContains(t, seen, `"rate"`, "left out, not shown as empty")
	_, seen, _ = call(t, lead, map[string]any{"command": "get", "project": id})
	assert.Contains(t, seen, "185.00 USD")

	for what, args := range map[string]map[string]any{
		"list":              {"command": "list", "attributes": map[string]any{"client-project.rate": "185 USD"}},
		"an unknown one":    {"command": "list", "attributes": map[string]any{"client-project.nothing": "185 USD"}},
		"set":               {"command": "update", "project": id, "attributes": map[string]any{"client-project": map[string]any{"rate": "185 USD"}}},
		"a group":           {"command": "update", "project": id, "remove_group": "client-project"},
		"the named command": {"command": "fields"},
	} {
		_, text, isErr := call(t, member, args)
		assert.True(t, isErr, what)
		assert.NotRegexp(t, managersRate, text, what)
	}
	found, text, _ := call(t, member, map[string]any{"command": "list", "attributes": `{"client-project.billing-code": "acme-2041"}`})
	require.Len(t, found["projects"], 1, text)
	assert.Contains(t, text, "ACME-2041")
	assert.NotRegexp(t, managersRate, text)
	none, _, _ := call(t, member, map[string]any{"command": "list", "attributes": map[string]any{"client-project.billing-code": "ACME-2042"}})
	assert.Empty(t, none["projects"])
	groups, text, _ := call(t, member, map[string]any{"command": "attributes", "kind": "site"})
	assert.Len(t, groups["groups"], 1)
	assert.NotContains(t, text, `"rate"`)
}
