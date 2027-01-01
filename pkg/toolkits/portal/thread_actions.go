package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// manage_feedback list, get, reply, resolve, request_validation and
// respond_validation (#2908). Every one is served by the portal's own thread
// routes inside this process, as the caller the tool-call middleware
// authenticated (internal/selfcall), as create, edit and delete already are
// (#2371, #2514). So a thread an agent can read, write or resolve is exactly
// one the person it acts for could read, write or resolve in the portal, a
// refusal reads the same on both surfaces, and a reply mentions and notifies
// by the portal's rules. Knowledge-page threads work through the tool because
// they work in the portal. A process that serves no HTTP API cannot do any
// of it.

const (
	threadTargetAsset      = "asset"
	threadTargetCollection = "collection"
	threadTargetPrompt     = "prompt"
	threadTargetStandalone = "standalone"

	threadsUnavail = "feedback threads are not available"
	// threadIDRequired names the way to start a thread, which needs none (#2371).
	threadIDRequired = "thread_id is required; to start a new thread, use action=create"

	// The portal's worklists: threads needing resolution on what the caller
	// owns or edits, and threads awaiting the caller's validation.
	worklistPractitioner = "/api/v1/portal/worklist/practitioner"
	worklistSME          = "/api/v1/portal/worklist/sme"

	// The keys a thread's answers and the portal's message bodies carry.
	keyThreadID          = "thread_id"
	keyBody              = "body"
	fieldStatus          = "status"
	fieldValidationState = "validation_state"

	// readingThread is what a call that reads a thread does, for its refusal.
	readingThread = "read the thread"
)

// threadCaller is the signed-in caller a thread action is served as, or the
// refusal for a call that has none.
func (t *Toolkit) threadCaller(ctx context.Context, what string) (mcpcontext.Caller, *mcp.CallToolResult) {
	if t.threadStore == nil {
		return mcpcontext.Caller{}, toolkit.ErrorResult(threadsUnavail)
	}
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok || caller.UserID == "" {
		return mcpcontext.Caller{}, toolkit.ErrorResult(what + " needs a signed-in caller")
	}
	return caller, nil
}

// threadPath is a route under one thread.
func threadPath(threadID, rest string) string {
	return threadsRoute + "/" + url.PathEscape(threadID) + rest
}

// portalCall is one request served through the portal: its method, path
// and body, and what it does in the words a refusal reports.
type portalCall struct {
	method, path string
	body         []byte
	what         string
}

// readPortal serves one request through the portal and decodes a 200 or 201
// answer into out; a nil out takes a 204 as well, which has none. On anything
// else it returns the refusal to report.
func (t *Toolkit) readPortal(ctx context.Context, caller mcpcontext.Caller, call portalCall, out any) *mcp.CallToolResult {
	method, path, body, what := call.method, call.path, call.body, call.what
	status, answer, err := t.servePortal(ctx, caller, method, path, body)
	if err != nil {
		return toolkit.ErrorResult("could not " + what + ": " + err.Error())
	}
	if status != http.StatusOK && status != http.StatusCreated && (out != nil || status != http.StatusNoContent) {
		return toolkit.ErrorResult(portalcall.Refusal(what, status, answer))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return toolkit.ErrorResult("reading the portal's answer: " + err.Error())
	}
	return nil
}

// portalPage is one page of a portal list route's answer.
type portalPage struct {
	Data  []json.RawMessage `json:"data"`
	Total int               `json:"total"`
}

// rows is the page's rows, never null.
func (p portalPage) rows() []json.RawMessage {
	if p.Data == nil {
		return []json.RawMessage{}
	}
	return p.Data
}

func (t *Toolkit) handleListThreads(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	caller, refusal := t.threadCaller(ctx, "listing feedback")
	if refusal != nil {
		return refusal, nil, nil
	}
	if input.ofProject() {
		return t.handleListTopics(ctx, caller, input)
	}
	if f := topicField(input); f != "" {
		return toolkit.ErrorResult(f + " is for the topics of a project, which project_id names"), nil, nil
	}
	// No target at all: the feedback waiting on the caller, as the portal's
	// worklists list it (the discovery entry point).
	if !hasThreadTarget(input) {
		if input.Messages {
			return toolkit.ErrorResult("messages needs a target: name the asset, collection, prompt or knowledge page, or target_type=standalone"), nil, nil
		}
		return t.handleListPendingFeedback(ctx, caller, input)
	}
	var page portalPage
	if res := t.readPortal(ctx, caller, portalCall{http.MethodGet, threadsRoute + "?" + listQuery(input).Encode(), nil, "list the threads"}, &page); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(map[string]any{"threads": page.rows(), fieldTotal: page.Total})
}

// listQuery is the portal list route's query for a targeted list.
func listQuery(input manageFeedbackInput) url.Values {
	q := url.Values{}
	set := func(key, value string) {
		if value != "" {
			q.Set(key, value)
		}
	}
	set("target_type", input.TargetType)
	set("asset_id", input.AssetID)
	set(fieldCollectionID, input.CollectionID)
	set("prompt_id", input.PromptID)
	set("knowledge_page_id", input.KnowledgePageID)
	set(fieldStatus, input.Status)
	set(fieldValidationState, input.ValidationState)
	if input.RequiresResolution != nil {
		q.Set("requires_resolution", strconv.FormatBool(*input.RequiresResolution))
	}
	if input.Messages {
		q.Set("messages", "true")
	}
	pageQuery(q, input)
	return q
}

// pageQuery adds the input's paging to a query.
func pageQuery(q url.Values, input manageFeedbackInput) {
	if input.Limit > 0 {
		q.Set("limit", strconv.Itoa(input.Limit))
	}
	if input.Offset > 0 {
		q.Set("offset", strconv.Itoa(input.Offset))
	}
}

// hasThreadTarget reports whether the input scopes feedback to a single target
// (an object id or target_type). When false, list returns the feedback
// waiting on the caller.
func hasThreadTarget(input manageFeedbackInput) bool {
	return input.TargetType != "" || input.AssetID != "" ||
		input.CollectionID != "" || input.PromptID != "" || input.KnowledgePageID != ""
}

// handleListPendingFeedback returns the feedback waiting on the caller, from
// the portal's two worklists: threads needing resolution on what they own or
// can edit, and threads awaiting their validation. It is the agent's entry
// point for "review and act on any pending feedback", and lists the feedback
// the person's Inbox shows them under Waiting on you.
func (t *Toolkit) handleListPendingFeedback(ctx context.Context, caller mcpcontext.Caller, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	q := url.Values{}
	pageQuery(q, input)
	var pending, awaiting portalPage
	if res := t.readPortal(ctx, caller, portalCall{http.MethodGet, worklistPractitioner + "?" + q.Encode(), nil, "list the feedback needing resolution"}, &pending); res != nil {
		return res, nil, nil
	}
	if res := t.readPortal(ctx, caller, portalCall{http.MethodGet, worklistSME, nil, "list the feedback awaiting your validation"}, &awaiting); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(map[string]any{
		"pending":                   pending.rows(),
		"pending_total":             pending.Total,
		"awaiting_my_validation":    awaiting.rows(),
		"awaiting_validation_total": awaiting.Total,
	})
}

func (t *Toolkit) handleGetThread(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	caller, refusal := t.threadCaller(ctx, "reading a thread")
	if refusal != nil {
		return refusal, nil, nil
	}
	if input.ThreadID == "" {
		return toolkit.ErrorResult(threadIDRequired), nil, nil
	}
	var thread map[string]any
	if res := t.readPortal(ctx, caller, portalCall{http.MethodGet, threadPath(input.ThreadID, ""), nil, readingThread}, &thread); res != nil {
		return res, nil, nil
	}
	if projectID, _ := thread[fieldProjectID].(string); projectID != "" {
		topic, said, res := t.readTopic(ctx, caller, projectID, input.ThreadID)
		if res != nil {
			return res, nil, nil
		}
		return toolkit.JSONResultTyped(map[string]any{"thread": thread, "topic": topic, "events": said})
	}
	var events struct {
		Data []json.RawMessage `json:"data"`
	}
	if res := t.readPortal(ctx, caller, portalCall{http.MethodGet, threadPath(input.ThreadID, "/events"), nil, "read the thread's events"}, &events); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(map[string]any{"thread": thread, "events": portalPage{Data: events.Data}.rows()})
}

func (t *Toolkit) handleReplyThread(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	caller, refusal := t.threadCaller(ctx, "replying to a thread")
	if refusal != nil {
		return refusal, nil, nil
	}
	if input.ThreadID == "" {
		return toolkit.ErrorResult(threadIDRequired), nil, nil
	}
	message, errText := input.message(fbActionReply)
	if errText != "" {
		return toolkit.ErrorResult(errText), nil, nil
	}
	raw, err := wirejson.Marshal(struct {
		EventType string `json:"event_type"`
		messagePayload
	}{portal.EventTypeComment, message})
	if err != nil {
		return toolkit.ErrorResult("encoding the reply: " + err.Error()), nil, nil
	}
	var event map[string]any
	if res := t.readPortal(ctx, caller, portalCall{http.MethodPost, threadPath(input.ThreadID, "/events"), raw, "reply"}, &event); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(event)
}

// statusChange is the part of the portal's PATCH answer resolve reports.
type statusChange struct {
	ID           string          `json:"id"`
	Status       string          `json:"status"`
	StatusNotice json.RawMessage `json:"status_notice,omitempty"`
}

func (t *Toolkit) handleResolveThread(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	caller, refusal := t.threadCaller(ctx, "resolving a thread")
	if refusal != nil {
		return refusal, nil, nil
	}
	if input.ThreadID == "" {
		return toolkit.ErrorResult(threadIDRequired), nil, nil
	}
	if input.ProjectID != "" {
		closed := true
		input.Closed = &closed
		return t.handleUpdateTopic(ctx, input)
	}
	raw, err := wirejson.Marshal(map[string]string{fieldStatus: portal.ThreadStatusResolved})
	if err != nil {
		return toolkit.ErrorResult("encoding the status: " + err.Error()), nil, nil
	}
	var changed statusChange
	if res := t.readPortal(ctx, caller, portalCall{http.MethodPatch, threadPath(input.ThreadID, ""), raw, "resolve the thread"}, &changed); res != nil {
		return res, nil, nil
	}
	out := map[string]any{keyThreadID: changed.ID, fieldStatus: changed.Status}
	if len(changed.StatusNotice) > 0 {
		out["status_notice"] = changed.StatusNotice
	}
	return toolkit.JSONResultTyped(out)
}

func (t *Toolkit) handleRequestValidation(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	caller, refusal := t.threadCaller(ctx, "asking for validation")
	if refusal != nil {
		return refusal, nil, nil
	}
	if input.ThreadID == "" {
		return toolkit.ErrorResult(threadIDRequired), nil, nil
	}
	var thread portal.Thread
	if res := t.readPortal(ctx, caller, portalCall{http.MethodPost, threadPath(input.ThreadID, "/validation-request"), nil, "ask for validation"}, &thread); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(map[string]any{keyThreadID: thread.ID, fieldValidationState: thread.ValidationState})
}

// handleRespondValidation records the author's answer to a validation
// request: the responder is the person who raised the feedback, not the
// item's owner.
func (t *Toolkit) handleRespondValidation(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	caller, refusal := t.threadCaller(ctx, "answering a validation request")
	if refusal != nil {
		return refusal, nil, nil
	}
	if input.ThreadID == "" {
		return toolkit.ErrorResult(threadIDRequired), nil, nil
	}
	if input.ValidationResult != portal.ValidationStateValidated && input.ValidationResult != portal.ValidationStateDisputed {
		return toolkit.ErrorResult("validation_result must be 'validated' or 'disputed'"), nil, nil
	}
	raw, err := wirejson.Marshal(map[string]string{"result": input.ValidationResult, "reason": input.ValidationReason})
	if err != nil {
		return toolkit.ErrorResult("encoding the answer: " + err.Error()), nil, nil
	}
	var thread portal.Thread
	if res := t.readPortal(ctx, caller, portalCall{http.MethodPost, threadPath(input.ThreadID, "/validation"), raw, "answer the validation request"}, &thread); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(map[string]any{keyThreadID: thread.ID, fieldValidationState: thread.ValidationState})
}

// LinkInsight implements the knowledge ThreadLinker bridge with authorization.
// capture_insight calls this with the thread_ids an insight resolves; linking
// resolves each one, so a thread is linked only when the portal lets the
// caller change its status (permissions.change_status on the portal's read of
// it), the rule resolve itself is held to. Threads the caller may not change,
// that are missing, empty, or duplicated are skipped and surface to the agent
// as unlinked_thread_ids. Authorized ids are delegated to the thread store,
// which performs the link transactionally.
func (t *Toolkit) LinkInsight(ctx context.Context, threadIDs []string, insightID, actorID, actorEmail string) ([]string, error) {
	if t.threadStore == nil || insightID == "" || len(threadIDs) == 0 {
		return nil, nil
	}
	authorized := make([]string, 0, len(threadIDs))
	seen := make(map[string]struct{}, len(threadIDs))
	for _, id := range threadIDs {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if t.callerMayLinkThread(ctx, id) {
			authorized = append(authorized, id)
		}
	}
	if len(authorized) == 0 {
		return nil, nil
	}
	linked, err := t.threadStore.LinkInsight(ctx, authorized, insightID, actorID, actorEmail)
	if err != nil {
		return nil, fmt.Errorf("linking insight to threads: %w", err)
	}
	return linked, nil
}

// callerMayLinkThread reports whether the portal lets the caller change the
// named thread's status. A missing thread, or a caller the portal cannot
// read it for, returns false.
func (t *Toolkit) callerMayLinkThread(ctx context.Context, id string) bool {
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok || caller.UserID == "" {
		return false
	}
	var view struct {
		Permissions struct {
			ChangeStatus bool `json:"change_status"`
		} `json:"permissions"`
	}
	return t.readPortal(ctx, caller, portalCall{http.MethodGet, threadPath(id, ""), nil, readingThread}, &view) == nil &&
		view.Permissions.ChangeStatus
}
