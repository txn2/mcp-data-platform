// Package persondecide is how a tool call an agent makes waits on a person
// (#2643, #2875): the question the person's MCP client asks them
// (elicitation: an input request on a 2026-07-28 client, asked in band on an
// older one that can be asked), and otherwise a request filed in the portal's
// Approvals, answered with APPROVAL_REQUIRED so the agent stops and tells the
// person. A change the person accepted is carried out with the key of the
// move they accepted; a move whose state changed between the question and the
// answer is not carried out.
//
// The site moves (promote, rollback, a public domain) and the renames of an
// application or a script decide through this one flow.
package persondecide

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// The error code and category a change that waits on the person answers
// with: the codes a held tool call answers with (#2437), so a client reads
// them alike.
const (
	CodeApprovalRequired = "approval_required"
	CodeApprovalFiled    = "approval_filed"
	CategoryApproval     = "approval_required"
)

// multiRoundTripVersion is the first MCP revision on which a server asks the
// person through an input request a client answers by calling again.
const multiRoundTripVersion = "2026-07-28"

// Move is one change an agent asked for, as the person is asked about it.
type Move interface {
	// Key names the change exactly: an answer or approval for one change
	// never carries out another. It starts with the flow's prefix.
	Key() string
	// Question says what would happen, as the person is asked it: a
	// statement that reads the same in their client and in a filed request.
	// The prompt adds how to accept it.
	Question() string
}

// Request is a request a flow filed for a person to decide.
type Request = approval.Request

// forAdministrator is a Move that an administrator decides whoever asks for it
// (#3753): the person whose client asks is not asked, since their yes decides
// nothing.
type forAdministrator interface{ ForAdministrator() bool }

// Waiting is the error a change returns while it waits on the person.
type Waiting interface {
	error
	Waiting() Move
}

// Flow is one tool's use of the decision.
type Flow struct {
	// Prefix is what every key of this tool's moves starts with, so an
	// answer meant for another tool's question is not read as this one's.
	Prefix string
	// File files the request a person decides in the portal, or answers the one
	// that waits already.
	File func(ctx context.Context, m Move) (*Request, error)
	// Message is the text an error is answered with.
	Message func(error) string
	// Result is the result a value is answered with.
	Result func(v any) *mcp.CallToolResult
	// PortalURL is the portal's public address, which the filed request's
	// address is under; "" leaves the address out.
	PortalURL string
	// Give is what the agent is told to give the person when the request is
	// filed; "" is the request alone.
	Give string
	// Changed is what a call answers when the subject moved between the
	// question and the person's answer; "" is a general sentence.
	Changed string
}

// Run carries out run, as the person's answer when the call carries one, and
// asks the person when run answers that the change waits on them. run is
// given the key of the move the person accepted, "" for none.
func (f Flow) Run(ctx context.Context, req *mcp.CallToolRequest, run func(decided string) (any, error)) *mcp.CallToolResult {
	if key, answer := f.answer(req); answer != nil {
		return f.answered(key, answer, run)
	}
	v, err := run("")
	if wait, ok := errors.AsType[Waiting](err); ok {
		return f.ask(ctx, req, wait.Waiting(), run)
	}
	if err != nil {
		return errorResult(f.Message(err))
	}
	return f.Result(v)
}

// answer is the person's answer to one of this flow's questions, from a call
// that carries it, and the key of the move it answers.
func (f Flow) answer(req *mcp.CallToolRequest) (string, *mcp.ElicitResult) {
	if req == nil || req.Params == nil {
		return "", nil
	}
	for key, v := range req.Params.InputResponses {
		if r, ok := v.(*mcp.ElicitResult); ok && strings.HasPrefix(key, f.Prefix) {
			return key, r
		}
	}
	return "", nil
}

// The reasons a question was filed instead of asked. notAskedUnknown is a
// client on a revision that says what it supports only when it connects, over
// a transport that keeps no connection: what it said then never arrives with
// the call, so nothing here may claim what it supports.
const (
	notAskedUnsupported = "this client does not support questions"
	notAskedFailed      = "the question failed in this client"
	notAskedNotTheirs   = "an administrator decides it, whoever asks"
	notAskedUnknown     = "a client using MCP %s cannot be asked on this deployment; questions need MCP " + multiRoundTripVersion + " or later"
)

// maxAskError bounds the client's error in the answer: the client chose both
// its length and its bytes.
const maxAskError = 200

// ask asks the person through their client when it can be asked, and
// otherwise files the request, saying why it was not asked (#3174).
func (f Flow) ask(ctx context.Context, req *mcp.CallToolRequest, m Move, run func(string) (any, error)) *mcp.CallToolResult {
	if theirs, ok := m.(forAdministrator); ok && theirs.ForAdministrator() {
		return f.file(ctx, m, notAskedNotTheirs)
	}
	caps := clientCaps(req)
	notAsked := unaskable(req, caps)
	if caps != nil && caps.Elicitation != nil {
		if req.ProtocolVersion() >= multiRoundTripVersion {
			return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{m.Key(): prompt(m)}}
		}
		r, why := elicit(ctx, req, m)
		if r != nil {
			return f.answered(m.Key(), r, run)
		}
		notAsked = why
	}
	return f.file(ctx, m, notAsked)
}

// file files the request the person decides in the portal.
func (f Flow) file(ctx context.Context, m Move, notAsked string) *mcp.CallToolResult {
	r, err := f.File(ctx, m)
	if err != nil {
		return errorResult(f.Message(err))
	}
	return f.filed(ctx, m, r, notAsked)
}

// unaskable is why a client that did not say it supports questions is not
// asked one.
func unaskable(req *mcp.CallToolRequest, caps *mcp.ClientCapabilities) string {
	if req == nil || caps != nil {
		return notAskedUnsupported
	}
	if version := req.ProtocolVersion(); version != "" && version < multiRoundTripVersion {
		return fmt.Sprintf(notAskedUnknown, logsan.Excerpt(version, maxAskError))
	}
	return notAskedUnsupported
}

// elicit asks the person in band; why is the reason there is no answer, when
// there is none.
func elicit(ctx context.Context, req *mcp.CallToolRequest, m Move) (answer *mcp.ElicitResult, why string) {
	if req.Session == nil {
		return nil, notAskedFailed
	}
	r, err := req.Session.Elicit(ctx, prompt(m))
	if err != nil {
		return nil, notAskedFailed + ": " + logsan.Excerpt(err.Error(), maxAskError)
	}
	return r, notAskedFailed
}

// Filed is what the answer of a filed request carries beside its text: where
// the person opens it, why it was filed instead of asked, and who it waits on
// (#3710).
type Filed struct {
	RequestID string      `json:"request_id"`
	URL       string      `json:"url,omitempty"`
	NotAsked  string      `json:"not_asked"`
	WaitsOn   *waitson.On `json:"waits_on,omitempty"`
}

// filedKey is the structured answer's key for Filed, beside the error.
const filedKey = "approval"

// filed is the answer of a change whose request was filed.
func (f Flow) filed(ctx context.Context, m Move, r *Request, notAsked string) *mcp.CallToolResult {
	id, link := r.ID, approval.PortalLink(f.PortalURL, r.ID)
	msg := fmt.Sprintf("APPROVAL_REQUIRED: not done. %s Approval request %s is filed, because %s. A person decides it, signed in, in the portal (Approvals); "+
		"this session cannot. Give the person %s, and call again once it is approved.", m.Question(), id, notAsked, f.give())
	if more := waitson.Say(r.WaitsOn, callerOf(ctx), link); more != "" {
		msg += " " + more
	}
	res := middleware.BuildErrorResult(middleware.NewToolError(CodeApprovalFiled, CategoryApproval, msg,
		"Stop here and tell the person: the change waits on their decision."))
	if sc, ok := res.StructuredContent.(map[string]any); ok {
		sc[filedKey] = Filed{RequestID: id, URL: link, NotAsked: notAsked, WaitsOn: r.WaitsOn}
	}
	return res
}

// callerOf is the address of the person whose agent calls, "" for none.
func callerOf(ctx context.Context) string {
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		return pc.UserEmail
	}
	return ""
}

func (f Flow) changed() string {
	if f.Changed == "" {
		return "Not done: it changed after the person was asked, so their answer no longer fits. Call again to ask them about the change as it stands now."
	}
	return f.Changed
}

func (f Flow) give() string {
	if f.Give == "" {
		return "the request"
	}
	return f.Give
}

// answered carries the change out on the person's acceptance, and nothing on
// any other answer.
func (f Flow) answered(key string, r *mcp.ElicitResult, run func(string) (any, error)) *mcp.CallToolResult {
	switch r.Action {
	case "accept":
	case "decline":
		return middleware.BuildErrorResult(middleware.NewToolError(CodeApprovalRequired, middleware.ErrCategoryDeclined,
			"Not done: the person declined. Nothing changed.", ""))
	default:
		return middleware.BuildErrorResult(middleware.NewToolError(CodeApprovalRequired, audit.CategoryPromptUnanswered,
			"Not done: the question was not answered. Nothing changed.", ""))
	}
	v, err := run(key)
	if _, moved := errors.AsType[Waiting](err); moved {
		// The subject moved between the question and the answer: what was
		// accepted is no longer what would happen.
		return errorResult(f.changed())
	}
	if err != nil {
		return errorResult(f.Message(err))
	}
	return f.Result(v)
}

func clientCaps(req *mcp.CallToolRequest) *mcp.ClientCapabilities {
	if req == nil {
		return nil
	}
	return req.ClientCapabilities()
}

// acceptNow tells the person how to answer in their client. A filed request
// never says it: it is decided in the portal.
const acceptNow = " Accept to do it now."

// prompt is the question the person's client shows. It asks for nothing but
// the decision.
func prompt(m Move) *mcp.ElicitParams {
	return &mcp.ElicitParams{
		Message:         m.Question() + acceptNow,
		RequestedSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}
}

func errorResult(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
}
