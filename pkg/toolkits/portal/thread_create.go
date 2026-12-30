package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/handlertransport"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Opening a feedback thread (#2371).
//
// manage_feedback action=create opens a thread through the portal's own route,
// POST /api/v1/portal/threads, served inside this process as the caller the
// tool-call middleware authenticated (internal/selfcall, #2086). The portal's
// authenticator takes that caller as it takes a token, so the thread is opened
// by the same persona gate, target check (view access to the asset, collection,
// prompt or knowledge page; any signed-in person on the standalone channel),
// visibility rule, mention filter and notification a thread opened in the
// portal goes through, with no second copy of any of them here. The author is
// the caller. A process that serves no HTTP API cannot open one.

const (
	// threadsRoute is the portal route a thread is opened through and read
	// back from.
	threadsRoute = "/api/v1/portal/threads"
	// selfOrigin is the origin of a request served inside this process; the
	// handler routes on the path alone.
	selfOrigin = "http://platform.internal"

	threadTargetKnowledgePage = "knowledge_page"

	createScopeErr = "specify target_type=standalone or exactly one of asset_id, collection_id, prompt_id, knowledge_page_id"
)

// createThreadPayload is the body POST /api/v1/portal/threads takes.
type createThreadPayload struct {
	Kind               string          `json:"kind"`
	TargetType         string          `json:"target_type"`
	AssetID            string          `json:"asset_id,omitempty"`
	CollectionID       string          `json:"collection_id,omitempty"`
	PromptID           string          `json:"prompt_id,omitempty"`
	KnowledgePageID    string          `json:"knowledge_page_id,omitempty"`
	Anchor             json.RawMessage `json:"anchor,omitempty"`
	TargetVersion      int             `json:"target_version,omitempty"`
	RequiresResolution bool            `json:"requires_resolution"`
	Visibility         string          `json:"visibility,omitempty"`
	messagePayload
}

// formatMarkdown is the value the routes take for a text written as Markdown.
const formatMarkdown = "markdown"

// messagePayload is what the portal's routes take of a message: its text, which
// an agent writes as Markdown, and its files (#3595).
type messagePayload struct {
	Body        string   `json:"body"`
	Format      string   `json:"format"`
	Attachments []string `json:"attachments,omitempty"`
}

// message is the message a create or a reply writes, and what is wrong with it
// when it says nothing.
func (in manageFeedbackInput) message(action string) (payload messagePayload, errText string) {
	if strings.TrimSpace(in.Body) == "" && len(in.Attachments) == 0 {
		return messagePayload{}, "body is required for the " + action + " action, or attachments"
	}
	return messagePayload{Body: in.Body, Format: formatMarkdown, Attachments: in.Attachments}, ""
}

// SetSelfHandler installs the platform's own HTTP handler, through which
// action=create opens a thread (selfcall.Install calls it once the server has
// assembled the handler).
func (t *Toolkit) SetSelfHandler(h http.Handler) { t.self.Set(h) }

// toReport is the remedy every refusal steering a report away from a thread
// names (#2891).
const toReport = "a report to the platform's operator is filed with action=report"

// PlatformFeedback is the service action=report posts to; the
// server binds it once it has assembled the notification channels.
type PlatformFeedback interface {
	Submit(ctx context.Context, c platformfeedback.Caller, p platformfeedback.Post) (platformfeedback.Result, error)
}

// SetPlatformFeedback binds the platform feedback service (#2820).
func (t *Toolkit) SetPlatformFeedback(pf PlatformFeedback) { t.platformFeedback.Store(&pf) }

// handleReport files action=report (#2891): always to platform feedback,
// never a thread. Its refusals carry the service's code and a message that
// names a field, never its content.
func (t *Toolkit) handleReport(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	if field := threadField(input); field != "" {
		return middleware.BuildErrorResult(middleware.ClientInputError(codeReportField,
			"action=report takes no "+field+": a report is never a thread, and goes to the platform's operator",
			"Resend the report without "+field+", or use action=create to open a thread.")), nil, nil
	}
	pf := t.platformFeedback.Load()
	if pf == nil || *pf == nil {
		return middleware.BuildErrorResult(middleware.UnavailableError(
			"platform feedback is not available on this deployment", "Report the problem to an administrator another way.")), nil, nil
	}
	c := platformfeedback.Caller{Persona: mcpcontext.GetPersona(ctx)}
	if caller, ok := mcpcontext.GetCaller(ctx); ok {
		c.UserID = caller.UserID
	}
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		c.SessionID = pc.SessionID
		if c.Persona == "" {
			c.Persona = pc.PersonaName
		}
	}
	res, err := (*pf).Submit(ctx, c, platformfeedback.Post{
		Kind: input.Kind, TryingTo: input.TryingTo, BlockedBy: input.BlockedBy, Tool: input.Tool, Suggestion: input.Suggestion,
		Calls: input.Calls, Observed: input.Observed, Proposal: input.Proposal, Benefit: input.Benefit, BenefitKind: input.BenefitKind,
	})
	var refusal *platformfeedback.RefusedError
	switch {
	case errors.As(err, &refusal):
		return middleware.BuildErrorResult(middleware.ClientInputError(refusal.Code, refusal.Msg,
			"Correct the post as the message says, or report the problem to an administrator another way.")), nil, nil
	case err != nil:
		return toolkit.ErrorResult("posting platform feedback: " + err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(res)
}

// codeReportField is the refusal of a field sent to the wrong one of create
// and report (#2891).
const codeReportField = "wrong_action"

// reportField is the first field only action=report takes that a create
// sent, "" when none: a thread would drop it, so the create is refused.
func reportField(input manageFeedbackInput) string {
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"trying_to", input.TryingTo != ""},
		{"blocked_by", input.BlockedBy != ""},
		{"suggestion", input.Suggestion != ""},
		{"calls", len(input.Calls) > 0},
		{"observed", input.Observed != ""},
		{"proposal", input.Proposal != ""},
		{"benefit", input.Benefit != ""},
		{"benefit_kind", input.BenefitKind != ""},
		{"tool", input.Tool != ""},
	} {
		if f.set {
			return f.name
		}
	}
	return ""
}

// threadField is the first field only a thread takes that a report sent,
// "" when none: a report has no body and no target.
func threadField(input manageFeedbackInput) string {
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"body", input.Body != ""},
		{"attachments", len(input.Attachments) > 0},
		{"target_type", input.TargetType != ""},
		{"asset_id", input.AssetID != ""},
		{fieldCollectionID, input.CollectionID != ""},
		{"prompt_id", input.PromptID != ""},
		{"knowledge_page_id", input.KnowledgePageID != ""},
	} {
		if f.set {
			return f.name
		}
	}
	return ""
}

// createRefusal refuses a create sending a field only a report takes, or
// reaching a deployment with no threads; nil when neither.
func (t *Toolkit) createRefusal(input manageFeedbackInput) *mcp.CallToolResult {
	if field := reportField(input); field != "" {
		return middleware.BuildErrorResult(middleware.ClientInputError(codeReportField,
			"action=create opens a thread, which takes no "+field+"; "+toReport,
			"Resend it as action=report with the same fields and no body or target."))
	}
	if t.threadStore == nil {
		return toolkit.ErrorResult(threadsUnavail)
	}
	return nil
}

func (t *Toolkit) handleCreateThread(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	if refusal := t.createRefusal(input); refusal != nil {
		return refusal, nil, nil
	}
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok || caller.UserID == "" {
		return toolkit.ErrorResult("opening a feedback thread needs a signed-in caller"), nil, nil
	}
	message, errText := input.message(fbActionCreate)
	if errText != "" {
		return toolkit.ErrorResult(errText), nil, nil
	}
	payload, errText := createPayload(input)
	if errText != "" {
		return toolkit.ErrorResult(errText), nil, nil
	}
	payload.messagePayload = message
	raw, err := wirejson.Marshal(payload)
	if err != nil {
		return toolkit.ErrorResult("encoding the thread: " + err.Error()), nil, nil
	}
	status, body, err := t.servePortal(ctx, caller, http.MethodPost, threadsRoute, raw)
	if err != nil {
		return toolkit.ErrorResult("opening the thread: " + err.Error()), nil, nil
	}
	if status != http.StatusCreated {
		return toolkit.ErrorResult(portalRefusal("open the thread", status, body)), nil, nil
	}
	var thread portal.Thread
	if err := json.Unmarshal(body, &thread); err != nil {
		return toolkit.ErrorResult("reading the opened thread: " + err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(thread)
}

// createPayload builds the portal request, but for its message, from the tool
// input, or returns what is wrong with the input. The target is named by
// exactly one object id or target_type=standalone; target_type may also name
// the id's own kind.
func createPayload(input manageFeedbackInput) (payload createThreadPayload, errText string) {
	targetType, ok := createTarget(input)
	if !ok {
		return createThreadPayload{}, createScopeErr
	}
	anchor, err := anchorJSON(input.Anchor)
	if err != nil {
		return createThreadPayload{}, err.Error()
	}
	kind := input.Kind
	switch kind {
	case "":
		kind = portal.ThreadKindComment
	case platformfeedback.KindBlocked, platformfeedback.KindImprovement:
		return createThreadPayload{}, "kind " + kind + " is for action=report; a thread is comment, question, correction, rating, approval, rejection or suggestion"
	}
	return createThreadPayload{
		Kind:               kind,
		TargetType:         targetType,
		AssetID:            input.AssetID,
		CollectionID:       input.CollectionID,
		PromptID:           input.PromptID,
		KnowledgePageID:    input.KnowledgePageID,
		Anchor:             anchor,
		TargetVersion:      input.TargetVersion,
		RequiresResolution: input.RequiresResolution != nil && *input.RequiresResolution,
		Visibility:         input.Visibility,
	}, ""
}

// createTarget resolves the target a create names.
func createTarget(input manageFeedbackInput) (string, bool) {
	ids := map[string]string{
		threadTargetAsset:         input.AssetID,
		threadTargetCollection:    input.CollectionID,
		threadTargetPrompt:        input.PromptID,
		threadTargetKnowledgePage: input.KnowledgePageID,
	}
	named := ""
	for kind, id := range ids {
		if id == "" {
			continue
		}
		if named != "" {
			return "", false
		}
		named = kind
	}
	switch {
	case input.TargetType == threadTargetStandalone:
		return threadTargetStandalone, named == ""
	case named == "":
		return "", false
	case input.TargetType != "" && input.TargetType != named:
		return "", false
	}
	return named, true
}

// anchorJSON reads the anchor a create carries: a JSON object, or a string
// holding one, as the schema admits both.
func anchorJSON(anchor any) (json.RawMessage, error) {
	switch a := anchor.(type) {
	case nil:
		return nil, nil
	case string:
		if strings.TrimSpace(a) == "" {
			return nil, nil
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(a), &obj); err != nil {
			return nil, fmt.Errorf("anchor must be a JSON object, or a string holding one: %w", err)
		}
		return json.RawMessage(a), nil
	case map[string]any:
		raw, err := json.Marshal(a)
		if err != nil {
			return nil, fmt.Errorf("encoding the anchor: %w", err)
		}
		return raw, nil
	}
	return nil, fmt.Errorf("anchor must be a JSON object, or a string holding one, not %T", anchor)
}

// servePortal serves one request to the platform's own HTTP API inside this
// process, as caller, and returns the status and body it was answered with.
func (t *Toolkit) servePortal(ctx context.Context, caller mcpcontext.Caller, method, path string, body []byte) (status int, answer []byte, err error) {
	var reader io.Reader = http.NoBody
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(selfcall.With(ctx, caller), method, selfOrigin+path, reader)
	if err != nil {
		return 0, nil, fmt.Errorf("building the request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := handlertransport.New(&t.self).RoundTrip(req)
	if err != nil {
		return 0, nil, fmt.Errorf("serving the request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(io.LimitReader(resp.Body, maxPortalAnswer))
	if err != nil {
		return 0, nil, fmt.Errorf("reading the answer: %w", err)
	}
	return resp.StatusCode, out, nil
}

// maxPortalAnswer bounds what is read of the portal's answer: a thread, or
// a problem document.
const maxPortalAnswer = 1 << 20

// maxRefusalQuote bounds how much of an answer that is not a problem document
// a refusal quotes.
const maxRefusalQuote = 300

// portalRefusal is the error a tool reports for a portal answer other than
// the one it wanted: the portal's own detail and its status.
func portalRefusal(what string, status int, body []byte) string {
	var problem struct {
		Detail string `json:"detail"`
		Title  string `json:"title"`
	}
	reason := strings.TrimSpace(string(body))
	if len(reason) > maxRefusalQuote {
		reason = reason[:maxRefusalQuote] + "..."
	}
	if json.Unmarshal(body, &problem) == nil && (problem.Detail != "" || problem.Title != "") {
		reason = problem.Detail
		if reason == "" {
			reason = problem.Title
		}
	}
	return fmt.Sprintf("the portal refused to %s: %s (HTTP %d)", what, reason, status)
}
