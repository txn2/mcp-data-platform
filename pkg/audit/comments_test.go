package audit

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const saidInAComment = "the client is unhappy"

// TestNoCommentIsKept: whichever way a comment is sent, the record says which
// one and on what, and nothing it says.
func TestNoCommentIsKept(t *testing.T) {
	const said, api = saidInAComment, "api_invoke_endpoint"
	for name, call := range map[string]struct {
		tool string
		args map[string]any
	}{
		"manage_project":           {projectTool, map[string]any{"command": "comment_add", "ref": "WEB-42", "body": said}},
		"a change":                 {projectTool, map[string]any{"command": "comment_update", "comment": "evt_1", "body": said}},
		"a command there is not":   {projectTool, map[string]any{"command": "comments_add", "ref": "WEB-42", "body": said}},
		"another there is not":     {projectTool, map[string]any{"command": "add_comment", "ref": "WEB-42", "body": said}},
		"no command":               {projectTool, map[string]any{"ref": "WEB-42", "body": said}},
		"another command":          {projectTool, map[string]any{"command": "update_item", "ref": "WEB-42", "body": said}},
		"manage_feedback":          {feedbackTool, map[string]any{"action": "reply", "thread_id": "t1", "body": said}},
		"an action there is not":   {feedbackTool, map[string]any{"action": "comment", "thread_id": "t1", "body": said}},
		"a validation":             {feedbackTool, map[string]any{"action": "respond_validation", "thread_id": "t1", "validation_reason": said}},
		"the route":                {api, map[string]any{"method": "POST", "path": "/api/v1/portal/threads", "body": map[string]any{"body": said, "kind": "comment"}}},
		"the route, as text":       {api, map[string]any{"method": "PATCH", "path": "/api/v1/portal/threads/t1/events/e1", "body": `{"body":"` + said + `"}`}},
		"the route, no JSON":       {api, map[string]any{"method": "POST", "path": "/api/v1/portal/threads/t1/events", "body": said}},
		"the route, by operation":  {api, map[string]any{"operation_id": "POST /api/v1/portal/threads", "body": map[string]any{"body": said, "asset_id": "t1"}}},
		"a letter written encoded": {api, map[string]any{"method": "POST", "path": "/api/v1/portal/%74hreads/t1/events", "body": map[string]any{"body": said}}},
		"beside a query":           {api, map[string]any{"method": "POST", "path": "/api/v1/portal/%74hreads/t1/events?note=100%", "body": map[string]any{"body": said}}},
		"a slash written encoded":  {api, map[string]any{"method": "POST", "path": "/api/v1/portal%2Fthreads/t1/events", "body": map[string]any{"body": said}}},
		"two slashes":              {api, map[string]any{"method": "POST", "path": "/api/v1/portal//threads/t1/events", "body": map[string]any{"body": said}}},
		"a field in capitals":      {api, map[string]any{"method": "POST", "path": "/api/v1/portal/threads/t1/events", "body": map[string]any{"Body": said}}},
		"a topic":                  {feedbackTool, map[string]any{"action": "create", "project_id": "t1", "title": said, "tags": []any{said}, "body": said}},
		"a topic changed":          {feedbackTool, map[string]any{"action": "update", "thread_id": "t1", "title": said}},
		"a topic's route":          {api, map[string]any{"method": "POST", "path": "/api/v1/portal/projects/t1/topics", "body": map[string]any{"title": said, "tags": []any{said}, "body": said}}},
		"a topic's route, as text": {api, map[string]any{"method": "PATCH", "path": "/api/v1/portal/projects/p/%74opics/t1", "body": `{"title":"` + said + `"}`}},
		"a topic, by operation":    {api, map[string]any{"operation_id": "PATCH /api/v1/portal/projects/{id}/topics/{topic}", "path_params": map[string]any{"topic": "t1"}, "body": map[string]any{"Tags": []any{said}}}},
		"a validation's route":     {api, map[string]any{"method": "POST", "path": "/api/v1/portal/threads/t1/validation", "body": map[string]any{"result": "confirmed", "reason": said}}},
	} {
		sent, err := json.Marshal(call.args)
		require.NoError(t, err)
		kept, err := json.Marshal(SanitizeCall(call.tool, call.args))
		require.NoError(t, err)
		assert.NotContains(t, string(kept), said, name)
		assert.Contains(t, string(kept), redactedSentinel, name)
		assert.Regexp(t, `WEB-42|evt_1|t1|"comment"`, string(kept), name)
		after, err := json.Marshal(call.args)
		require.NoError(t, err)
		assert.JSONEq(t, string(sent), string(after), "%s: the call itself is not changed", name)
	}
}

// TestWhatIsNoCommentIsKept: a page's text, another tool's arguments of the
// same names and another service's request are kept as they were.
func TestWhatIsNoCommentIsKept(t *testing.T) {
	const said = saidInAComment
	for name, call := range map[string]struct {
		tool string
		args map[string]any
	}{
		"a page":                        {projectTool, map[string]any{"command": "update_page", "project": "p", "body": said}},
		"a new page":                    {projectTool, map[string]any{"command": "add_page", "project": "p", "title": "Plan", "body": said}},
		"a work item's title":           {projectTool, map[string]any{"command": "work_create", "project": "p", "title": said}},
		"another service's topics":      {"api_invoke_endpoint", map[string]any{"method": "POST", "path": "/v1/projects/p/topics", "body": map[string]any{"title": said}}},
		"a project":                     {"api_invoke_endpoint", map[string]any{"method": "PATCH", "path": "/api/v1/portal/projects/p", "body": map[string]any{"title": said}}},
		"a proxied tool's create":       {"tickets__write", map[string]any{"action": "create", "body": map[string]any{"text": said}}},
		"a proxied tool's reply":        {"tickets__write", map[string]any{"action": "reply", "body": said}},
		"a proxied tool's comment":      {"tickets__write", map[string]any{"command": "comment", "body": said, "reason": said}},
		"another service":               {"api_invoke_endpoint", map[string]any{"method": "POST", "path": "/v1/threads", "body": map[string]any{"body": said}}},
		"another route of the platform": {"api_invoke_endpoint", map[string]any{"method": "POST", "path": "/api/v1/portal/assets/a1/shares", "body": map[string]any{"body": said, "reason": said}}},
	} {
		assert.Equal(t, call.args, SanitizeCall(call.tool, call.args), name)
	}
	assert.Equal(t, map[string]any{"command": "comment_add", "body": ""}, SanitizeCall(projectTool, map[string]any{"command": "comment_add", "body": ""}))
	assert.Nil(t, SanitizeCall(projectTool, nil))
}

// TestALogsRouteInAnotherSpelling: the rule for a log's and an attribute's
// routes reads a path as the one for comments does.
func TestALogsRouteInAnotherSpelling(t *testing.T) {
	const held = "12 hours for the audit"
	for name, call := range map[string]map[string]any{
		"an entry":     {"method": "POST", "path": "/api/v1/portal/log%2Dentries", "body": map[string]any{"note": held}},
		"an attribute": {"method": "PUT", "path": "/api/v1/portal/item%2Dattributes/asset/a1", "body": map[string]any{"attributes": map[string]any{"client": map[string]any{"name": held}}}},
	} {
		kept, err := json.Marshal(SanitizeCall("api_invoke_endpoint", call))
		require.NoError(t, err)
		assert.NotContains(t, string(kept), held, name)
	}
}
