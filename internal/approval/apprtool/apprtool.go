// Package apprtool is the manage_approval MCP tool (#2437, #2494): submitting
// a request, listing requests and deciding one are commands of one tool, over
// the service the portal's Approvals page uses.
package apprtool

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/runrefusal"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ToolName is the tool's name.
const ToolName = "manage_approval"

// The commands.
const (
	CmdSubmit = "submit"
	CmdList   = "list"
	CmdGet    = "get"
	CmdDecide = "decide"
)

// Commands is every command, in the order the schema lists them.
var Commands = []string{CmdSubmit, CmdList, CmdGet, CmdDecide}

// Input is the tool's arguments.
type Input struct {
	Command  string `json:"command"`
	Script   string `json:"script,omitempty"`
	Version  int    `json:"version,omitempty"`
	Purpose  string `json:"purpose,omitempty"`
	Reason   string `json:"reason,omitempty"`
	ID       string `json:"id,omitempty"`
	Decision string `json:"decision,omitempty"`
	Comment  string `json:"comment,omitempty"`
	Status   string `json:"status,omitempty"`
	Limit    int    `json:"limit,omitempty"`
	// Page is list's page, from 1.
	Page int `json:"page,omitempty"`
	// Kind is submit's subject (a script version, or a held call) and
	// list's filter; Tool, Arguments and Calls are a held call's (#2437).
	Kind      string         `json:"kind,omitempty"`
	Tool      string         `json:"tool,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
	Calls     int            `json:"calls,omitempty"`
	// Until is decide's deadline for an allowance, in RFC 3339.
	Until string `json:"until,omitempty"`
	// Call is get's: the number of a plan's recorded call to read (#2438).
	Call int `json:"call,omitempty"`
}

// CallHolder asks a held call's policies again for the request submit files
// (callrun.Evaluator).
type CallHolder interface {
	HeldRequest(ctx context.Context, held approval.HeldCall) (approval.CallRequest, error)
}

// Tool is the registered tool.
type Tool struct {
	Service *approval.Service
	// Calls asks a held call's policies again; nil refuses kind=call.
	Calls CallHolder
	// Persona resolves the persona a caller's roles resolve to, recorded on
	// a request; nil records none.
	Persona func(roles []string) string
}

// Register adds manage_approval to the server.
func (t *Tool) Register(server *mcp.Server) {
	if t == nil || t.Service == nil || server == nil {
		return
	}
	toolkit.AddTool(server, &mcp.Tool{
		Name:        ToolName,
		Title:       "Manage Approvals",
		Description: description,
		InputSchema: schema(),
		Annotations: toolkit.WriteAnnotations(false),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, any, error) {
		return t.Handle(ctx, in)
	})
}

const description = "Approvals: a request for an administrator's decision. A form (a managed script defining " +
	"form_spec and form_submit) is served to callers with no session, auth_mode public or bot_check, only at a " +
	"version an administrator approved: submit asks for one version (script, version; purpose form_public, the " +
	"default) at any time, well before going public, and each administrator is notified once. The request fixes " +
	"the version by the hash of its source and says what changed since the version approved before. An " +
	"administrator reads it with get, previews the version's form with manage_script form_preview " +
	"preview_version=<n>, and decides it (decide id, decision approve or deny, comment); the requester is " +
	"notified. Once approved, the form's owner sets auth_mode public or bot_check on its endpoint handler with manage_script handler_set. " +
	"A version saved after the approval is served to signed-in people and not publicly until it is approved too. " +
	"A tool call a policy holds (#2437) is a request too: the client asks the person, or the call answers " +
	"APPROVAL_REQUIRED and submit with kind call, the tool, its arguments, calls and a reason files it. Approved, it is " +
	"an allowance: that many more calls of the operation, by the requester, on the connection, until a deadline; the " +
	"person makes the call again to use it. A call request is decided by the approvers its policies named or an " +
	"administrator, never by its requester unless an administrator. An automation whose run a policy plans (#2438) waits on one " +
	"request, kind plan, for everything it would send: its calls and items by operation, and with get call=<n> each recorded " +
	"call. Approving it sends exactly those calls, or for a script that sets NEEDS_ANSWERS runs it again up to the counts shown; " +
	"it is decided as a call request is, its requester withdraws it (decision withdraw), and undecided it expires after 7 days. " +
	"An automation that calls platform.require_approved(ref) (#2439) waits on a request, kind file, for one version of a resource or " +
	"an asset: read that version before deciding, with fetch or manage_resource, which open it only if you could already. Approving it covers " +
	"that version alone and starts every run that waits for it; the people and personas named decide it, or an administrator, never the " +
	"automation's owner unless an administrator. Every other request is decided by administrators, " +
	"their own included (recorded as self-approved). list answers your own requests and those naming you, or for an " +
	"administrator every request (status, kind and purpose filter it), a page at a time with the total that match. A request that waits " +
	"says who it waits on (waits_on: people by name, or the queue of a group; taken and handed when somebody took it or was handed it), " +
	"and where a person opens it (url); get also says who had it before (holder_changes). A person takes a request, hands it to somebody " +
	"or puts it back in the portal, never through a tool."

// JSON Schema words the input schema is written in.
const (
	keyType   = "type"
	keyDesc   = "description"
	keyEnum   = "enum"
	typString = "string"
)

func schema() map[string]any {
	str := func(desc string) map[string]any { return map[string]any{keyType: typString, keyDesc: desc} }
	num := func(desc string) map[string]any { return map[string]any{keyType: "integer", keyDesc: desc} }
	return map[string]any{
		keyType:    "object",
		"required": []string{"command"},
		"properties": map[string]any{
			"command": map[string]any{keyType: typString, keyEnum: Commands, keyDesc: "The operation."},
			"script":  str("submit: the script, by id or by the name of one of your scripts."),
			"version": num("submit: the version to approve; the latest when omitted."),
			"purpose": map[string]any{
				keyType: typString, keyEnum: []string{approval.PurposeFormPublic, approval.PurposeCallHandler},
				keyDesc: "submit: what the approval allows; form_public serves the form to callers with no session, call_handler runs " +
					"the version as a policy, transform or watch. list: only requests for this purpose.",
			},
			"reason": str("submit: why, for the administrator deciding it."),
			"id":     str("get, decide: the request's id."),
			"call":   num("get on a plan request: also answer this one of its recorded calls, from 1, with the arguments it sends."),
			"decision": map[string]any{
				keyType: typString, keyEnum: []string{approval.DecisionApprove, approval.DecisionDeny, approval.DecisionWithdraw},
				keyDesc: "decide: approve or deny; withdraw takes back a plan or file request of your own.",
			},
			"comment": str("decide: a note the requester reads."),
			"status": map[string]any{
				keyType: typString,
				keyEnum: []string{approval.StatusPending, approval.StatusApproved, approval.StatusDenied, approval.StatusWithdrawn, approval.StatusExpired},
				keyDesc: "list: only requests with this status.",
			},
			"limit": num("list: how many requests a page holds, newest first (default 100, at most 500)."),
			"page":  num("list: the page to read, from 1. The answer's total is how many requests match in all."),
			"kind": map[string]any{
				keyType: typString, keyEnum: approval.Kinds,
				keyDesc: "submit: call files a held tool call (tool, arguments, calls, reason); list: only requests of this kind.",
			},
			"tool":      str("submit with kind call: the tool the held call was made with."),
			"arguments": map[string]any{keyType: "object", keyDesc: "submit with kind call: the held call's arguments, as it was made."},
			"calls":     num("submit with kind call: how many calls of the operation to ask for (default 1); decide: how many to grant, at most what was asked."),
			"until":     str("decide on a call request: when the allowance ends, in RFC 3339 (default 24 hours from now)."),
		},
	}
}

// actorOf is who is calling.
func (t *Tool) actorOf(ctx context.Context) approval.Actor {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil {
		return approval.Actor{}
	}
	// Every manage_approval call is an agent's (#2643).
	email, _ := pc.ActingPerson()
	a := approval.Actor{Email: email, Admin: pc.IsAdmin, Roles: pc.Roles, Agent: true}
	if t.Persona != nil {
		a.Persona = t.Persona(pc.Roles)
	}
	return a
}

// readerOf is whose requests a caller reads. What a run waits for is filed for
// its script's owner, who is told how it was decided, so a run reads the
// owner's requests, with the roles of its version's author.
func readerOf(ctx context.Context, actor approval.Actor) approval.Actor {
	if insideRun(ctx) {
		actor.Email = middleware.GetPlatformContext(ctx).UserEmail
	}
	return actor
}

// insideRun reports whether a managed-script run made the call.
func insideRun(ctx context.Context) bool {
	pc := middleware.GetPlatformContext(ctx)
	return pc != nil && pc.Source == middleware.SourceScript
}

// Handle runs one command.
func (t *Tool) Handle(ctx context.Context, in Input) (*mcp.CallToolResult, any, error) {
	if why := runrefusal.Command(ToolName, in.Command); why != "" && insideRun(ctx) {
		return errorResult(why)
	}
	v, err := t.run(ctx, t.actorOf(ctx), in)
	if err != nil {
		return errorResult(message(err))
	}
	return jsonResult(v)
}

func (t *Tool) run(ctx context.Context, actor approval.Actor, in Input) (any, error) {
	s := t.Service
	switch in.Command {
	case CmdSubmit:
		if in.Kind == approval.KindCall {
			return t.submitCall(ctx, actor, in)
		}
		r, err := s.Submit(ctx, actor, approval.Submit{Script: in.Script, Version: in.Version, Purpose: in.Purpose, Reason: in.Reason})
		if err != nil {
			return nil, err
		}
		return map[string]any{"request": r, "message": fmt.Sprintf(
			"Requested approval of version %d of %s. An administrator decides it; you are notified then.", r.Version, r.ScriptName) + said(r, actor)}, nil
	case CmdList:
		return t.list(ctx, actor, in)
	case CmdGet:
		return t.get(ctx, actor, in)
	case CmdDecide:
		a, err := allowanceOf(in)
		if err != nil {
			return nil, err
		}
		return s.DecideAllowance(ctx, actor, in.ID, approval.Ruling{Decision: in.Decision, Comment: in.Comment, Allowance: a})
	}
	return nil, &approval.RefusedError{Msg: fmt.Sprintf("unknown command %q: one of %v", in.Command, Commands)}
}

// read is what get answers: the request, the recorded call asked for, and who
// took and handed over the request (#3710).
type read struct {
	*approval.Request
	Call    *approval.PlanCall `json:"call,omitempty"`
	Changes []holding.Change   `json:"holder_changes,omitempty"`
}

// tell says who the requests that wait are waiting on.
func (t *Tool) tell(ctx context.Context, actor approval.Actor, of ...*approval.Request) {
	if t.Service.Tell != nil {
		t.Service.Tell(ctx, actor, of...)
	}
}

// said is who r waits on and where it opens, after a sentence.
func said(r *approval.Request, actor approval.Actor) string {
	if more := r.SayWaits(actor.Email); more != "" {
		return " " + more
	}
	return ""
}

func (t *Tool) get(ctx context.Context, actor approval.Actor, in Input) (any, error) {
	reader := readerOf(ctx, actor)
	r, err := t.Service.Get(ctx, reader, in.ID)
	if err != nil {
		return nil, err
	}
	t.tell(ctx, actor, r)
	out := read{Request: r}
	if t.Service.Changes != nil && approval.MayDecide(actor, r) {
		if out.Changes, err = t.Service.Changes(ctx, r.ID); err != nil {
			return nil, err
		}
	}
	if in.Call == 0 {
		return out, nil
	}
	out.Call, err = t.Service.PlanCall(ctx, reader, in.ID, in.Call)
	return out, err
}

// submitCall files a held call: the policies are asked again, so the
// request is what they hold, frozen as it is filed.
func (t *Tool) submitCall(ctx context.Context, actor approval.Actor, in Input) (any, error) {
	if in.ID != "" {
		return nil, &approval.RefusedError{Msg: "a filed request is never changed: submit files a new one, and names no id"}
	}
	if t.Calls == nil {
		return nil, &approval.RefusedError{Msg: "this deployment holds no calls for approval"}
	}
	req, err := t.Calls.HeldRequest(ctx, approval.HeldCall{
		User: actor.Email, Persona: actor.Persona, Tool: in.Tool, Arguments: in.Arguments, Calls: in.Calls, Reason: in.Reason,
	})
	if err != nil {
		return nil, &approval.RefusedError{Msg: err.Error()}
	}
	r, err := t.Service.SubmitCall(ctx, actor, req)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// allowanceOf is what decide grants an approved call: calls and a deadline.
func allowanceOf(in Input) (approval.Allowance, error) {
	a := approval.Allowance{Calls: in.Calls}
	if in.Until != "" {
		until, err := time.Parse(time.RFC3339, in.Until)
		if err != nil {
			return a, &approval.RefusedError{Msg: fmt.Sprintf("until %q is not an RFC 3339 time", in.Until)}
		}
		a.Until = &until
	}
	return a, nil
}

// listed is what list answers.
type listed struct {
	Requests []approval.Request `json:"requests"`
	// Count is how many this page holds and Total how many match.
	Count int `json:"count"`
	Total int `json:"total"`
}

// list answers one page of the requests the caller may read.
func (t *Tool) list(ctx context.Context, actor approval.Actor, in Input) (any, error) {
	size := in.Limit
	if size <= 0 {
		size = approval.DefaultLimit
	}
	size = min(size, approval.MaxLimit)
	rs, total, err := t.Service.Page(ctx, readerOf(ctx, actor), approval.Filter{
		Status: in.Status, Kind: in.Kind, Purpose: in.Purpose, Limit: size, Offset: size * max(in.Page-1, 0),
	})
	if err != nil {
		return nil, err
	}
	of := make([]*approval.Request, len(rs))
	for i := range rs {
		of[i] = &rs[i]
	}
	t.tell(ctx, actor, of...)
	return listed{Requests: rs, Count: len(rs), Total: total}, nil
}

// message is the caller-facing text of an error.
func message(err error) string {
	switch {
	case errors.Is(err, approval.ErrNotFound):
		return "no such request"
	case errors.Is(err, approval.ErrDecided):
		return "the request was already decided"
	}
	return err.Error()
}

func errorResult(msg string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}, nil, nil
}

func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	data, err := wirejson.Marshal(v)
	if err != nil {
		return errorResult("failed to encode the result: " + err.Error())
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
}
