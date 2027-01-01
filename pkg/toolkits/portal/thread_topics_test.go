package portal

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// asked is a call of manage_feedback as an agent writes it: its answer, or the
// words of its refusal.
func asked(t *testing.T, tk *Toolkit, args string) (got map[string]any, refusal string) {
	t.Helper()
	var input manageFeedbackInput
	require.NoError(t, json.Unmarshal([]byte(args), &input))
	ctx := mcpcontext.WithCaller(context.Background(), mcpcontext.Caller{UserID: "u1", Email: "sam@example.com"})
	res, _, err := tk.handleManageFeedback(ctx, nil, input)
	require.NoError(t, err)
	content, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	if res.IsError {
		return nil, content.Text
	}
	require.NoError(t, json.Unmarshal([]byte(content.Text), &got))
	return got, ""
}

// Every topic action is the portal's own route, with the fields as the route
// takes them.
func TestTopicsGoThroughThePortal(t *testing.T) {
	const topics = projectsRoute + "p1/topics"
	for name, tc := range map[string]struct {
		args   string
		routes map[string]routeAnswer
		sent   []string
		body   map[string]any
		want   string
	}{
		"list": {
			args:   `{"action":"list","project_id":"p1"}`,
			routes: map[string]routeAnswer{"GET " + topics + "/list?page=1&per_page=50": {200, `{"items":null,"total":0}`}},
			sent:   []string{"GET " + topics + "/list?page=1&per_page=50"},
			want:   `{"topics":[],"total":0}`,
		},
		"list, searched and narrowed, its third page": {
			args:   `{"action":"list","target_type":"project","project_id":"p1","query":"slate sample","show":"new","tags":["hero","q3"],"limit":20,"offset":40}`,
			routes: map[string]routeAnswer{"GET " + topics + "/list?f.show=new&f.tag=hero&f.tag=q3&page=3&per_page=20&q=slate+sample": {200, `{"items":[{"id":"t1"}],"total":41}`}},
			sent:   []string{"GET " + topics + "/list?f.show=new&f.tag=hero&f.tag=q3&page=3&per_page=20&q=slate+sample"},
			want:   `{"topics":[{"id":"t1"}],"total":41}`,
		},
		"create": {
			args:   `{"action":"create","project_id":"p1","title":"Which slate?","tags":["hero"],"body":"The *dark* one?","attachments":["mcp:resource:r1"]}`,
			routes: map[string]routeAnswer{"POST " + topics: {201, `{"id":"t1","title":"Which slate?"}`}},
			sent:   []string{"POST " + topics},
			body:   map[string]any{"title": "Which slate?", "tags": []any{"hero"}, "body": "The *dark* one?", "format": "markdown", "attachments": []any{"mcp:resource:r1"}},
			want:   `{"id":"t1","title":"Which slate?","portal_url":"https://portal.example.com/portal/projects/p1/discussions/t1"}`,
		},
		"get": {
			args: `{"action":"get","thread_id":"t1"}`,
			routes: map[string]routeAnswer{
				"GET " + threadsRoute + "/t1": {200, `{"id":"t1","project_id":"p1"}`},
				"GET " + topics + "/t1":       {200, `{"id":"t1","tags":["hero"],"events":[{"id":"e1"}]}`},
			},
			sent: []string{"GET " + threadsRoute + "/t1", "GET " + topics + "/t1"},
			want: `{"thread":{"id":"t1","project_id":"p1"},"events":[{"id":"e1"}],"topic":{"id":"t1","tags":["hero"],"portal_url":"https://portal.example.com/portal/projects/p1/discussions/t1"}}`,
		},
		"update by its id alone": {
			args: `{"action":"update","thread_id":"t1","title":"Slate","tags":[],"closed":false,"answer_event_id":""}`,
			routes: map[string]routeAnswer{
				"GET " + threadsRoute + "/t1": {200, `{"id":"t1","project_id":"p1"}`},
				"PATCH " + topics + "/t1":     {200, `{"undo":{"id":"u1"}}`},
			},
			sent: []string{"GET " + threadsRoute + "/t1", "PATCH " + topics + "/t1"},
			body: map[string]any{"title": "Slate", "tags": []any{}, "closed": false, "answer": ""},
			want: `{"thread_id":"t1","project_id":"p1","undo":{"id":"u1"}}`,
		},
		"pin": {
			args:   `{"action":"update","thread_id":"t1","project_id":"p1","pinned":true}`,
			routes: map[string]routeAnswer{"PATCH " + topics + "/t1": {200, `{}`}},
			sent:   []string{"PATCH " + topics + "/t1"},
			body:   map[string]any{"pinned": true},
			want:   `{"thread_id":"t1","project_id":"p1"}`,
		},
		"link a work item to a reply": {
			args:   `{"action":"update","thread_id":"t1","project_id":"p1","work_ref":"OPS-42","event_id":"e2"}`,
			routes: map[string]routeAnswer{"PUT " + topics + "/t1/work/OPS-42": {204, ``}},
			sent:   []string{"PUT " + topics + "/t1/work/OPS-42"},
			body:   map[string]any{"event": "e2"},
			want:   `{"thread_id":"t1","project_id":"p1","work_ref":"OPS-42"}`,
		},
		"resolve with its project closes it": {
			args:   `{"action":"resolve","thread_id":"t1","project_id":"p1"}`,
			routes: map[string]routeAnswer{"PATCH " + topics + "/t1": {200, `{"undo":{"id":"u1"}}`}},
			sent:   []string{"PATCH " + topics + "/t1"},
			body:   map[string]any{"closed": true},
			want:   `{"thread_id":"t1","project_id":"p1","undo":{"id":"u1"}}`,
		},
		"news": {
			args:   `{"action":"update","project_id":"p1","news":"mine"}`,
			routes: map[string]routeAnswer{"PUT " + topics + "/following": {200, `{"news":"mine","others":3}`}},
			sent:   []string{"PUT " + topics + "/following"},
			body:   map[string]any{"news": "mine"},
			want:   `{"news":"mine","others":3}`,
		},
		"delete": {
			args:   `{"action":"delete","thread_id":"t1","project_id":"p1"}`,
			routes: map[string]routeAnswer{"DELETE " + topics + "/t1": {200, `{"undo":{"id":"u1"}}`}},
			sent:   []string{"DELETE " + topics + "/t1"},
			want:   `{"thread_id":"t1","project_id":"p1","deleted":true,"undo":{"id":"u1"}}`,
		},
		"delete one reply": {
			args:   `{"action":"delete","thread_id":"t1","project_id":"p1","event_id":"e2"}`,
			routes: map[string]routeAnswer{"DELETE " + threadsRoute + "/t1/events/e2": {200, `{"id":"e2"}`}},
			sent:   []string{"DELETE " + threadsRoute + "/t1/events/e2"},
			want:   `{"id":"e2"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			tk, router := routedToolkit(t, tc.routes)
			tk.baseURL = "https://portal.example.com"
			got, refused := asked(t, tk, tc.args)
			require.Empty(t, refused)
			raw, err := json.Marshal(got)
			require.NoError(t, err)
			assert.JSONEq(t, tc.want, string(raw))
			var sent []string
			for _, r := range router.seen {
				sent = append(sent, r.route)
				assert.Equal(t, "u1", r.caller.UserID)
			}
			assert.Equal(t, tc.sent, sent)
			assert.Equal(t, tc.body, router.seen[len(router.seen)-1].body)
		})
	}
}

// What a topic does not take is refused in words, and nothing is sent; so is a
// topic's field without a project.
func TestTopicsRefuseWhatTheyDoNotTake(t *testing.T) {
	for args, says := range map[string]string{
		`{"action":"list","target_type":"project"}`:                                      "project_id is required",
		`{"action":"list","project_id":"p1","status":"open"}`:                            "take no status",
		`{"action":"list","project_id":"p1","messages":true}`:                            "take no messages",
		`{"action":"list","project_id":"p1","limit":20,"offset":30}`:                     "multiple of limit, which is 20",
		`{"action":"list","asset_id":"a1","query":"x"}`:                                  "query is for the topics of a project",
		`{"action":"list","show":"open"}`:                                                "show is for the topics of a project",
		`{"action":"create","project_id":"p1","body":"x"}`:                               "title is required",
		`{"action":"create","project_id":"p1","title":"x"}`:                              "body is required",
		`{"action":"create","project_id":"p1","title":"x","body":"x","kind":"question"}`: "take no kind",
		`{"action":"create","project_id":"p1","title":"x","body":"x","asset_id":"a1"}`:   "take no asset_id",
		`{"action":"create","asset_id":"a1","title":"x","body":"x"}`:                     "title is for a topic of a project",
		`{"action":"update","thread_id":"t1"}`:                                           "what to change",
		`{"action":"update","project_id":"p1","title":"x"}`:                              "takes thread_id",
		`{"action":"update","thread_id":"t1","closed":true,"visibility":"shared"}`:       "takes no visibility",
		`{"action":"update","news":"all"}`:                                               "news is set for a project",
		`{"action":"update","project_id":"p1","thread_id":"t1","news":"all"}`:            "news is set for a project",
		`{"action":"delete","thread_id":"t1"}`:                                           "deleted with thread_id and project_id",
		`{"action":"report","project_id":"p1","trying_to":"x","blocked_by":"y"}`:         "takes no project_id",
		`{"action":"report","title":"p1","trying_to":"x","blocked_by":"y"}`:              "takes no title",
	} {
		tk, router := routedToolkit(t, nil)
		_, refused := asked(t, tk, args)
		assert.Contains(t, refused, says, args)
		assert.Empty(t, router.seen, args)
	}
}

// A refusal of the portal is reported in its words, and a thread that is no
// topic is not changed as one.
func TestTopicsReportARefusal(t *testing.T) {
	const topics = projectsRoute + "p1/topics"
	no := routeAnswer{404, `{"status":404,"detail":"project not found"}`}
	for args, route := range map[string]string{
		`{"action":"list","project_id":"p1"}`:                                     "GET " + topics + "/list?page=1&per_page=50",
		`{"action":"create","project_id":"p1","title":"x","body":"x"}`:            "POST " + topics,
		`{"action":"update","project_id":"p1","thread_id":"t1","pinned":true}`:    "PATCH " + topics + "/t1",
		`{"action":"update","project_id":"p1","thread_id":"t1","work_ref":"A-1"}`: "PUT " + topics + "/t1/work/A-1",
		`{"action":"update","project_id":"p1","news":"all"}`:                      "PUT " + topics + "/following",
		`{"action":"update","thread_id":"t1","pinned":true}`:                      "GET " + threadsRoute + "/t1",
		`{"action":"delete","project_id":"p1","thread_id":"t1"}`:                  "DELETE " + topics + "/t1",
	} {
		tk, _ := routedToolkit(t, map[string]routeAnswer{route: no})
		_, refused := asked(t, tk, args)
		assert.Contains(t, refused, "project not found (HTTP 404)", args)
	}
	tk, router := routedToolkit(t, map[string]routeAnswer{"GET " + threadsRoute + "/t1": {200, `{"id":"t1","asset_id":"a1"}`}})
	_, refused := asked(t, tk, `{"action":"update","thread_id":"t1","closed":true}`)
	assert.Contains(t, refused, "no topic of a project")
	assert.Len(t, router.seen, 1)

	tk, _ = routedToolkit(t, map[string]routeAnswer{"GET " + threadsRoute + "/t1": {200, `{"id":"t1","project_id":"p1"}`}, "GET " + topics + "/t1": no})
	_, refused = asked(t, tk, `{"action":"get","thread_id":"t1"}`)
	assert.Contains(t, refused, "project not found")
}
