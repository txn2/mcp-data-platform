package portal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// portalRouter stands in for the platform's own HTTP handler for the thread
// actions (#2908): it answers each "METHOD path" it is told, records every
// request in order with who it was served for, and refuses anything else.
type portalRouter struct {
	routes map[string]routeAnswer
	seen   []seenRequest
}

type routeAnswer struct {
	status int
	body   string
}

type seenRequest struct {
	route  string // "METHOD /path?query"
	body   map[string]any
	caller mcpcontext.Caller
	served bool
}

func (p *portalRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	route := r.Method + " " + r.URL.Path
	if r.URL.RawQuery != "" {
		route += "?" + r.URL.RawQuery
	}
	req := seenRequest{route: route}
	req.caller, req.served = selfcall.From(r.Context())
	if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
		_ = json.Unmarshal(raw, &req.body)
	}
	p.seen = append(p.seen, req)
	ans, ok := p.routes[route]
	if !ok {
		ans = routeAnswer{http.StatusNotFound, `{"status":404,"detail":"no such route in the test"}`}
	}
	w.WriteHeader(ans.status)
	_, _ = io.WriteString(w, ans.body)
}

func routedToolkit(t *testing.T, routes map[string]routeAnswer) (*Toolkit, *portalRouter) {
	t.Helper()
	router := &portalRouter{routes: routes}
	tk := threadToolkit(t, &fakeThreadStore{}, nil)
	tk.SetSelfHandler(router)
	return tk, router
}

// TestThreadActions_GoThroughThePortalAsTheCaller holds #2908: every thread
// action manage_feedback offers is the portal route a person's portal uses,
// served inside the process as the caller, with the tool's fields as the
// route takes them, and the route's answer is what the tool reports.
func TestThreadActions_GoThroughThePortalAsTheCaller(t *testing.T) {
	yes := true
	for _, tc := range []struct {
		name   string
		input  manageFeedbackInput
		routes map[string]routeAnswer
		sent   []string
		body   map[string]any
		check  func(t *testing.T, got map[string]any)
	}{
		{
			name: "list on an asset, with its filters",
			input: manageFeedbackInput{
				Action: fbActionList, AssetID: "asset_1", Status: "open", ValidationState: "pending",
				RequiresResolution: &yes, Limit: 5, Offset: 10,
			},
			routes: map[string]routeAnswer{
				"GET " + threadsRoute + "?asset_id=asset_1&limit=5&offset=10&requires_resolution=true&status=open&validation_state=pending": {200, `{"data":[{"id":"t1"}],"total":7}`},
			},
			sent: []string{"GET " + threadsRoute + "?asset_id=asset_1&limit=5&offset=10&requires_resolution=true&status=open&validation_state=pending"},
			check: func(t *testing.T, got map[string]any) {
				t.Helper()
				assert.Equal(t, 7.0, got["total"])
				assert.Equal(t, []any{map[string]any{"id": "t1"}}, got["threads"])
			},
		},
		{
			name:   "list on a knowledge page",
			input:  manageFeedbackInput{Action: fbActionList, KnowledgePageID: "kp_1"},
			routes: map[string]routeAnswer{"GET " + threadsRoute + "?knowledge_page_id=kp_1": {200, `{"data":null,"total":0}`}},
			sent:   []string{"GET " + threadsRoute + "?knowledge_page_id=kp_1"},
			check: func(t *testing.T, got map[string]any) {
				t.Helper()
				assert.Equal(t, []any{}, got["threads"], "an empty list is [], never null")
			},
		},
		{
			name:   "list on the General channel",
			input:  manageFeedbackInput{Action: fbActionList, TargetType: "standalone"},
			routes: map[string]routeAnswer{"GET " + threadsRoute + "?target_type=standalone": {200, `{"data":[],"total":0}`}},
			sent:   []string{"GET " + threadsRoute + "?target_type=standalone"},
		},
		{
			name:  "list with no target reads the two worklists",
			input: manageFeedbackInput{Action: fbActionList, Limit: 3},
			routes: map[string]routeAnswer{
				"GET " + worklistPractitioner + "?limit=3": {200, `{"data":[{"id":"t1","target_label":"Orders"}],"total":4}`},
				"GET " + worklistSME:                       {200, `{"data":[{"id":"t2"}],"total":1}`},
			},
			sent: []string{"GET " + worklistPractitioner + "?limit=3", "GET " + worklistSME},
			check: func(t *testing.T, got map[string]any) {
				t.Helper()
				assert.Equal(t, 4.0, got["pending_total"])
				assert.Equal(t, []any{map[string]any{"id": "t1", "target_label": "Orders"}}, got["pending"])
				assert.Equal(t, 1.0, got["awaiting_validation_total"])
				assert.Len(t, got["awaiting_my_validation"], 1)
			},
		},
		{
			name:  "get reads the thread and its events",
			input: manageFeedbackInput{Action: fbActionGet, ThreadID: "t1"},
			routes: map[string]routeAnswer{
				"GET " + threadsRoute + "/t1":        {200, `{"id":"t1","permissions":{"change_status":true}}`},
				"GET " + threadsRoute + "/t1/events": {200, `{"data":[{"id":"e1"}]}`},
			},
			sent: []string{"GET " + threadsRoute + "/t1", "GET " + threadsRoute + "/t1/events"},
			check: func(t *testing.T, got map[string]any) {
				t.Helper()
				assert.Equal(t, map[string]any{"id": "t1", "permissions": map[string]any{"change_status": true}}, got["thread"])
				assert.Equal(t, []any{map[string]any{"id": "e1"}}, got["events"])
			},
		},
		{
			name:   "reply posts a comment",
			input:  manageFeedbackInput{Action: fbActionReply, ThreadID: "t1", Body: "Fixed, @ana@example.com"},
			routes: map[string]routeAnswer{"POST " + threadsRoute + "/t1/events": {201, `{"id":"e2","body":"Fixed"}`}},
			sent:   []string{"POST " + threadsRoute + "/t1/events"},
			body:   map[string]any{"event_type": "comment", "body": "Fixed, @ana@example.com", "format": "markdown"},
			check: func(t *testing.T, got map[string]any) {
				t.Helper()
				assert.Equal(t, "e2", got["id"])
			},
		},
		{
			name:   "resolve patches the status and reports who is told",
			input:  manageFeedbackInput{Action: fbActionResolve, ThreadID: "t1"},
			routes: map[string]routeAnswer{"PATCH " + threadsRoute + "/t1": {200, `{"id":"t1","status":"resolved","status_notice":{"author":true,"others":1,"at":"2026-12-05T14:24:00Z"}}`}},
			sent:   []string{"PATCH " + threadsRoute + "/t1"},
			body:   map[string]any{"status": "resolved"},
			check: func(t *testing.T, got map[string]any) {
				t.Helper()
				assert.Equal(t, "t1", got["thread_id"])
				assert.Equal(t, "resolved", got["status"])
				assert.Equal(t, map[string]any{"author": true, "others": 1.0, "at": "2026-12-05T14:24:00Z"}, got["status_notice"])
			},
		},
		{
			name:   "request_validation asks through the portal's route",
			input:  manageFeedbackInput{Action: fbActionRequestValidation, ThreadID: "t1"},
			routes: map[string]routeAnswer{"POST " + threadsRoute + "/t1/validation-request": {200, `{"id":"t1","validation_state":"pending"}`}},
			sent:   []string{"POST " + threadsRoute + "/t1/validation-request"},
			check: func(t *testing.T, got map[string]any) {
				t.Helper()
				assert.Equal(t, map[string]any{"thread_id": "t1", "validation_state": "pending"}, got)
			},
		},
		{
			name:   "respond_validation answers through the portal's route",
			input:  manageFeedbackInput{Action: fbActionRespondValidation, ThreadID: "t1", ValidationResult: "disputed", ValidationReason: "still wrong"},
			routes: map[string]routeAnswer{"POST " + threadsRoute + "/t1/validation": {200, `{"id":"t1","validation_state":"disputed"}`}},
			sent:   []string{"POST " + threadsRoute + "/t1/validation"},
			body:   map[string]any{"result": "disputed", "reason": "still wrong"},
			check: func(t *testing.T, got map[string]any) {
				t.Helper()
				assert.Equal(t, "disputed", got["validation_state"])
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tk, router := routedToolkit(t, tc.routes)
			res, _, err := tk.handleManageFeedback(callerCtx(), nil, tc.input)
			require.NoError(t, err)
			require.False(t, res.IsError, "%v", decodeResult(t, res))
			var routes []string
			for _, s := range router.seen {
				routes = append(routes, s.route)
				assert.True(t, s.served, "%s was not served as the caller", s.route)
				assert.Equal(t, otherID, s.caller.UserID)
			}
			assert.Equal(t, tc.sent, routes)
			if tc.body != nil {
				assert.Equal(t, tc.body, router.seen[0].body)
			}
			if tc.check != nil {
				tc.check(t, decodeResult(t, res))
			}
		})
	}
}

// TestThreadActions_ReportThePortalsRefusal holds #2908: a person the portal
// refuses is refused by the tool with the portal's own words and status.
func TestThreadActions_ReportThePortalsRefusal(t *testing.T) {
	refused := routeAnswer{http.StatusForbidden, `{"status":403,"detail":"only the author, target owner, or an admin can modify this thread"}`}
	for _, tc := range []struct {
		input manageFeedbackInput
		route string
		want  string
	}{
		{manageFeedbackInput{Action: fbActionList, AssetID: "a1"}, "GET " + threadsRoute + "?asset_id=a1", "list the threads"},
		{manageFeedbackInput{Action: fbActionList, AssetID: "a1", Messages: true}, "GET " + threadsRoute + "?asset_id=a1&messages=true", "list the threads"},
		{manageFeedbackInput{Action: fbActionList}, "GET " + worklistPractitioner, "list the feedback needing resolution"},
		{manageFeedbackInput{Action: fbActionGet, ThreadID: "t1"}, "GET " + threadsRoute + "/t1", "read the thread"},
		{manageFeedbackInput{Action: fbActionReply, ThreadID: "t1", Body: "x"}, "POST " + threadsRoute + "/t1/events", "reply"},
		{manageFeedbackInput{Action: fbActionResolve, ThreadID: "t1"}, "PATCH " + threadsRoute + "/t1", "resolve the thread"},
		{manageFeedbackInput{Action: fbActionRequestValidation, ThreadID: "t1"}, "POST " + threadsRoute + "/t1/validation-request", "ask for validation"},
		{manageFeedbackInput{Action: fbActionRespondValidation, ThreadID: "t1", ValidationResult: "validated"}, "POST " + threadsRoute + "/t1/validation", "answer the validation request"},
	} {
		t.Run(tc.input.Action+" "+tc.route, func(t *testing.T) {
			tk, _ := routedToolkit(t, map[string]routeAnswer{tc.route: refused})
			res, _, _ := tk.handleManageFeedback(callerCtx(), nil, tc.input)
			require.True(t, res.IsError)
			assert.Equal(t, "the portal refused to "+tc.want+": only the author, target owner, or an admin can modify this thread (HTTP 403)",
				decodeResult(t, res)["error"])
		})
	}

	t.Run("the second read of a two-read action", func(t *testing.T) {
		tk, _ := routedToolkit(t, map[string]routeAnswer{"GET " + threadsRoute + "/t1": {200, `{"id":"t1"}`}})
		res, _, _ := tk.handleGetThread(callerCtx(), manageFeedbackInput{ThreadID: "t1"})
		require.True(t, res.IsError)
		assert.Contains(t, decodeResult(t, res)["error"], "read the thread's events")

		tk, _ = routedToolkit(t, map[string]routeAnswer{"GET " + worklistPractitioner: {200, `{"data":[]}`}})
		res, _, _ = tk.handleListThreads(callerCtx(), manageFeedbackInput{})
		require.True(t, res.IsError)
		assert.Contains(t, decodeResult(t, res)["error"], "awaiting your validation")
	})

	t.Run("an answer that is not JSON", func(t *testing.T) {
		tk, _ := routedToolkit(t, map[string]routeAnswer{"GET " + threadsRoute + "/t1": {200, `not json`}})
		res, _, _ := tk.handleGetThread(callerCtx(), manageFeedbackInput{ThreadID: "t1"})
		require.True(t, res.IsError)
		assert.Contains(t, decodeResult(t, res)["error"], "reading the portal's answer")
	})

	t.Run("a process that serves no HTTP API", func(t *testing.T) {
		tk := threadToolkit(t, &fakeThreadStore{}, nil)
		res, _, _ := tk.handleGetThread(callerCtx(), manageFeedbackInput{ThreadID: "t1"})
		require.True(t, res.IsError)
		assert.Contains(t, decodeResult(t, res)["error"], "not served by this process")
	})
}

// TestThreadActions_RefuseWhatThePortalCannotBeAsked covers the input refused
// before the portal is asked.
func TestThreadActions_RefuseWhatThePortalCannotBeAsked(t *testing.T) {
	noStore := New(Config{Name: "test", S3Bucket: "b"})
	for _, tc := range []struct {
		name  string
		tk    *Toolkit
		ctx   context.Context
		input manageFeedbackInput
		want  string
	}{
		{"no thread store", noStore, callerCtx(), manageFeedbackInput{Action: fbActionList}, threadsUnavail},
		{"no caller", nil, strangerCtx(), manageFeedbackInput{Action: fbActionList}, "signed-in caller"},
		{"messages of no target", nil, callerCtx(), manageFeedbackInput{Action: fbActionList, Messages: true}, "messages needs a target"},
		{"get with no thread", nil, callerCtx(), manageFeedbackInput{Action: fbActionGet}, threadIDRequired},
		{"reply with no thread", nil, callerCtx(), manageFeedbackInput{Action: fbActionReply, Body: "x"}, threadIDRequired},
		{"reply with no body", nil, callerCtx(), manageFeedbackInput{Action: fbActionReply, ThreadID: "t1", Body: " "}, "body is required"},
		{"resolve with no thread", nil, callerCtx(), manageFeedbackInput{Action: fbActionResolve}, threadIDRequired},
		{"request with no thread", nil, callerCtx(), manageFeedbackInput{Action: fbActionRequestValidation}, threadIDRequired},
		{"respond with no thread", nil, callerCtx(), manageFeedbackInput{Action: fbActionRespondValidation}, threadIDRequired},
		{"respond with no result", nil, callerCtx(), manageFeedbackInput{Action: fbActionRespondValidation, ThreadID: "t1"}, "validation_result must be"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tk := tc.tk
			var router *portalRouter
			if tk == nil {
				tk, router = routedToolkit(t, nil)
			}
			res, _, _ := tk.handleManageFeedback(tc.ctx, nil, tc.input)
			require.True(t, res.IsError)
			assert.Contains(t, decodeResult(t, res)["error"], tc.want)
			if router != nil {
				assert.Empty(t, router.seen, "the portal was asked")
			}
		})
	}
}

// TestLinkInsight_LinksWhatThePortalLetsTheCallerResolve holds #2908 for
// capture_insight: a thread is linked, and so resolved, only when the
// portal's read of it says the caller may change its status.
func TestLinkInsight_LinksWhatThePortalLetsTheCallerResolve(t *testing.T) {
	router := &portalRouter{routes: map[string]routeAnswer{
		"GET " + threadsRoute + "/t1": {200, `{"id":"t1","permissions":{"change_status":true}}`},
		"GET " + threadsRoute + "/t2": {200, `{"id":"t2","permissions":{"change_status":false}}`},
		"GET " + threadsRoute + "/t3": {404, `{"detail":"thread not found"}`},
	}}
	store := &fakeThreadStore{}
	tk := threadToolkit(t, store, nil)
	tk.SetSelfHandler(router)

	linked, err := tk.LinkInsight(callerCtx(), []string{"t1", "", "t1", "t2", "t3"}, "ins_1", otherID, "stranger@example.com")
	require.NoError(t, err)
	assert.Equal(t, []string{"t1"}, linked)
	assert.Len(t, router.seen, 3, "each thread is read once")

	t.Run("nothing to link and no caller", func(t *testing.T) {
		got, err := tk.LinkInsight(callerCtx(), nil, "ins_1", "", "")
		require.NoError(t, err)
		assert.Nil(t, got)
		got, err = tk.LinkInsight(strangerCtx(), []string{"t1"}, "ins_1", "", "")
		require.NoError(t, err)
		assert.Nil(t, got, "a call with no signed-in caller links nothing")
	})

	t.Run("a store failure is the caller's error", func(t *testing.T) {
		failing := threadToolkit(t, &fakeThreadStore{linkErr: assert.AnError}, nil)
		failing.SetSelfHandler(router)
		_, err := failing.LinkInsight(callerCtx(), []string{"t1"}, "ins_1", "", "")
		require.Error(t, err)
		assert.True(t, strings.Contains(err.Error(), "linking insight"))
	})
}
