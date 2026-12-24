package feedbackprompt

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifypeople"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// methodToolsCall is the one method the prompts read.
const methodToolsCall = "tools/call"

// codeInvalidArguments is the refusal of arguments a tool's schema does not
// accept: an unknown parameter, or an action or command it does not have.
const codeInvalidArguments = "invalid_arguments"

// Options configure the middleware.
type Options struct {
	// Session is the session a call belongs to, "" when none.
	Session func(ctx context.Context) string
	// Thresholds are when a pattern is worth a line; zero is DefaultThresholds.
	Thresholds Thresholds
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Store keeps each session's record; nil is an in-memory store, correct
	// for one replica. It is also the store Gate records in.
	Store Store
}

// Middleware adds the prompts to tools/call results (see the package
// comment). A call with no session, a managed script's call, and a call to
// manage_feedback itself are left as they are.
func Middleware(o Options) mcp.Middleware {
	if o.Thresholds == (Thresholds{}) {
		o.Thresholds = DefaultThresholds
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Store == nil {
		o.Store = newSessions(sessionCapacity)
	}
	records.Store(&o.Store)
	p := &prompter{o: o}
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			if method != methodToolsCall || o.Session == nil || mcpcontext.GetSource(ctx) == mcpcontext.SourceScript {
				return result, err
			}
			id := o.Session(ctx)
			if id == "" {
				return result, err
			}
			return p.observe(ctx, id, req, result, err)
		}
	}
}

// prompter adds the prompts, reading and writing each session's record in
// the store.
type prompter struct {
	o Options
}

// record adds e to the session's record and returns the record before it.
// A store that fails costs the call its prompt, never the call: ok is false.
func (p *prompter) record(ctx context.Context, id string, e entry) (session, bool) {
	st, err := p.o.Store.record(ctx, id, e)
	if err != nil {
		slog.DebugContext(ctx, "feedback prompts: recording the call failed", "error", logsan.SanitizeForLog(err.Error()))
		return session{}, false
	}
	return st, true
}

// givePrompt records the prompt key for the session, false when it was given
// already or the store failed.
func givePrompt(ctx context.Context, store Store, id, key string) bool {
	given, err := store.give(ctx, id, key)
	if err != nil {
		slog.DebugContext(ctx, "feedback prompts: recording the prompt failed", "error", logsan.SanitizeForLog(err.Error()))
		return false
	}
	return given
}

// observe records the call in its session and adds the prompt it earns.
func (p *prompter) observe(ctx context.Context, id string, req mcp.Request, result mcp.Result, err error) (mcp.Result, error) {
	tool, args := nameAndArgs(req)
	if tool == "" || tool == "manage_feedback" {
		return result, err
	}
	pc := middleware.GetPlatformContext(ctx)
	persona, ref := "", ""
	if pc != nil {
		persona, ref = pc.PersonaName, pc.EventID
	}
	if err != nil {
		return result, p.unknownTool(ctx, id, pc, persona, err)
	}
	ctr, ok := result.(*mcp.CallToolResult)
	if !ok || ctr == nil {
		return result, nil
	}
	shape, subject := fingerprint(tool, args)
	if callargs.From(ctx) != nil {
		// Not even a hash of what was sent is kept (#3183), so the call is like
		// no other.
		shape = digest(ref)
	}
	c := call{at: p.o.Now(), tool: tool, shape: shape, subject: subject, ref: ref, refused: ctr.IsError, truncated: truncated(ctr)}
	if ctr.IsError {
		return p.refusal(ctx, id, persona, c, ctr), nil
	}
	return p.pattern(ctx, id, persona, c, ctr), nil
}

// pattern records a successful call and adds the line for a pattern it
// completes that the session has not been told about.
func (p *prompter) pattern(ctx context.Context, id, persona string, c call, ctr *mcp.CallToolResult) *mcp.CallToolResult {
	st, ok := p.record(ctx, id, entry{call: c, history: true})
	if !ok {
		return ctr
	}
	st.calls = append(st.calls, c)
	got, found := st.detect(p.o.Thresholds)
	if !found {
		return ctr
	}
	allowed := Allowed(ctx, persona)
	if got.platform && !allowed || !givePrompt(ctx, p.o.Store, id, got.name) {
		return ctr
	}
	Mark(ctx, PatternPrefix+got.name)
	ctr.Content = append(ctr.Content, &mcp.TextContent{Text: got.line(allowed)})
	return ctr
}

// refusal records a refused call and adds the reporting sentence when it is
// earned: the first time for a capability that does not exist, otherwise once
// the session has been refused before by any tool.
func (p *prompter) refusal(ctx context.Context, id, persona string, c call, ctr *mcp.CallToolResult) *mcp.CallToolResult {
	var pe *middleware.PlatformError
	if !errors.As(ctr.GetError(), &pe) || pe.Code == "" {
		p.record(ctx, id, entry{call: c, history: true})
		return ctr
	}
	if pe.Code == notifypeople.CodeNotAPlatformUser {
		return ctr
	}
	st, ok := p.record(ctx, id, entry{call: c, history: true, counted: true})
	if !ok {
		return ctr
	}
	before := st.refusals
	label, sentence := "", ""
	switch {
	case pe.Code == codeInvalidArguments:
		label, sentence = LabelMissing, missingSentence
	case before > 0:
		label, sentence = LabelRefusal, refusalSentence
	}
	if label == "" || !Allowed(ctx, persona) {
		return ctr
	}
	Mark(ctx, label)
	return withSentence(ctr, sentence)
}

// unknownTool adds the missing-capability sentence to the protocol error a
// call to a tool the server does not have is answered with.
func (p *prompter) unknownTool(ctx context.Context, id string, pc *middleware.PlatformContext, persona string, err error) error {
	var we *jsonrpc.Error
	if pc == nil || !pc.ToolUnregistered || !errors.As(err, &we) || !Allowed(ctx, persona) {
		return err
	}
	p.record(ctx, id, entry{call: call{at: p.o.Now(), refused: true}, counted: true})
	Mark(ctx, LabelMissing)
	return &jsonrpc.Error{Code: we.Code, Message: we.Message + "." + missingSentence, Data: we.Data}
}

// withSentence adds the sentence to the text the caller reads; the result's
// structured error and every other part are kept as the tool wrote them.
func withSentence(ctr *mcp.CallToolResult, sentence string) *mcp.CallToolResult {
	for _, c := range ctr.Content {
		if tc, isText := c.(*mcp.TextContent); isText {
			tc.Text = strings.TrimSpace(tc.Text) + sentence
			return ctr
		}
	}
	ctr.Content = append(ctr.Content, &mcp.TextContent{Text: strings.TrimSpace(sentence)})
	return ctr
}

// truncated reports a result that says it was cut short: "truncated": true at
// the top of its structured content, or in the JSON text a typed tool writes.
// It reads without encoding the result again, since it runs on every call.
func truncated(ctr *mcp.CallToolResult) bool {
	if m, ok := ctr.StructuredContent.(map[string]any); ok {
		t, _ := m["truncated"].(bool)
		return t
	}
	for _, c := range ctr.Content {
		if tc, isText := c.(*mcp.TextContent); isText {
			return strings.Contains(tc.Text, `"truncated":true`) || strings.Contains(tc.Text, `"truncated": true`)
		}
	}
	return false
}

// nameAndArgs is a tools/call request's tool name and raw arguments.
func nameAndArgs(req mcp.Request) (name string, args json.RawMessage) {
	if req == nil {
		return "", nil
	}
	params, _ := req.GetParams().(*mcp.CallToolParamsRaw)
	if params == nil {
		return "", nil
	}
	return params.Name, params.Arguments
}
