// Package scriptsession is the production Caller a managed script's run
// issues its platform calls through: one in-memory MCP session against the
// fully assembled server, and the reading of a failed result as the refusal
// the engine paces on (#1419). Extracted from internal/platform/scriptrun so
// the engine holds the interpreter and its bindings, and the session plumbing
// is visibly a second thing.
package scriptsession

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/inprocess"
	"github.com/txn2/mcp-data-platform/internal/jsonnum"
	"github.com/txn2/mcp-data-platform/internal/mcpobs"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
)

// TextResultKey is the single field a tool result arrives under when the tool
// returned no structured object: the text it produced, verbatim
// (SessionCaller.CallTool).
const TextResultKey = "text"

// SessionCaller issues a script's platform calls over one in-memory MCP session
// against the fully assembled server. It is the production Caller: every host
// binding a script invokes becomes an ordinary tool call, crossing the same
// authentication, authorization, gate, rate-limit, and audit middleware an
// agent's call crosses, with no second implementation to keep in step.
//
// The exceptions are an application database (#2428, #2402), whose calls
// IsAppDBCall names are answered here against the connection's pool and never
// reach the server, and a resource read (#2616), answered by the session's own
// resources/read, and platform.require_approved (#2439), answered by the
// installed FileGate.
type SessionCaller struct {
	// ctx is the session's own, which carries who the script runs as and the
	// run it is: what answers a host call reads both from it.
	ctx     context.Context
	session *mcp.ClientSession
	appdb   *appdbCaller
	// maxRead bounds a resource read; zero is MaxResourceReadBytes.
	maxRead int
}

// Connect opens an in-memory MCP session against server and returns the
// SessionCaller that drives it, plus the teardown for both ends. Both call
// sites hand it straight to scriptrun.Options.Caller.
//
// The identity the session authenticates as comes from ctx, which the caller
// has already decorated: a draft run carries its author's own identity, a
// platform run carries the script principal and the version author's captured roles.
// This function deliberately establishes no identity of its own — there is one
// place a script's authority is decided, and it is not here. label names the
// client in the handshake so the two run kinds are distinguishable in logs.
func Connect(ctx context.Context, server *mcp.Server, label string) (*SessionCaller, func(), error) {
	if server == nil {
		return nil, nil, errors.New("script execution is unavailable on this deployment")
	}
	if producedby.RunOf(ctx) == nil {
		// Not a saved run, and still held to a version it is approved to read.
		ctx = producedby.InRun(ctx, &producedby.Run{})
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, &limitedTransport{
		Transport: serverTransport, maxResult: MaxToolResultBytes, maxFrame: maxFrameBytes,
	}, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("opening a script session: %w", err)
	}
	// A shutdown's session close must leave this one to the run (#2058).
	untrack := inprocess.Track(serverSession)
	client := mcp.NewClient(&mcp.Implementation{Name: label, Version: "v1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		_ = serverSession.Close()
		untrack()
		return nil, nil, fmt.Errorf("opening a script session: %w", err)
	}
	appdb := newAppDBCaller(ctx)
	return &SessionCaller{ctx: ctx, session: session, appdb: appdb}, func() {
		appdb.close()
		_ = session.Close()
		_ = serverSession.Close()
		untrack()
	}, nil
}

// CallTool invokes one tool and returns its structured content. A tool that
// reports an error through the platform's envelope is returned as a
// *RefusalError, so the engine can pace a rate-limit refusal; the error's text
// is the result's own either way.
func (c *SessionCaller) CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	if fromResource(name, args) {
		return c.copyInResource(ctx, args)
	}
	if IsAppDBCall(name) {
		return c.appdb.call(ctx, name, args)
	}
	switch name {
	case ResourceRead:
		return c.readResource(ctx, args)
	case ResourceRecord:
		return c.recordResource(ctx, args)
	case ApprovalRequire:
		return c.requireApproved(args)
	}
	// Where in the script the call was made (#1907), for the audit row, and the
	// versions of the files an earlier attempt of it sent (#3201).
	params := &mcp.CallToolParams{Name: name, Arguments: args, Meta: scriptcallsite.Meta(ctx)}
	// The run's trace (#1897): the session is in-process, so the call's span
	// finds its parent in _meta or not at all.
	params.Meta = mcpobs.WithTraceMeta(ctx, params.Meta)
	res, err := c.session.CallTool(ctx, params)
	if err != nil {
		if refusal := storedRefusal(err); refusal != nil {
			return nil, refusal
		}
		return nil, fmt.Errorf("calling %s: %w", name, err)
	}
	scriptcallsite.Answered(ctx, res.Meta)
	jsonnum.Plain(res.StructuredContent)
	if res.IsError {
		return nil, refusalError(res)
	}
	if structured, ok := res.StructuredContent.(map[string]any); ok {
		return structured, nil
	}
	// A tool that returns only a text block is still usable when that text is
	// the JSON envelope; parsing it here keeps a script working against a tool
	// that has not adopted structured output rather than failing on a shape
	// difference the author cannot do anything about.
	// textOf, not firstText: firstText substitutes an error PLACEHOLDER for a
	// result with no text, which is right for a failure and wrong here. A
	// successful call whose result carries no text block — an upstream that
	// answered with image content, or an empty string — must not hand the
	// script "the tool returned an error with no details" as data it will then
	// log or act on.
	text := textOf(res)
	if parsed, err := jsonnum.Unmarshal([]byte(text)); err == nil {
		return parsed, nil
	}
	// Anything else — plain prose, a JSON array, a gateway-proxied upstream
	// result that carries no structured content of its own — is handed over as
	// TextResultKey rather than failing the run. Since #1419 a script calls any
	// tool its author can call, and a tool whose answer is text is a tool an
	// author would reach for; refusing it here would make "any tool" false for
	// a class of them, and would report a call that SUCCEEDED as a failure.
	return map[string]any{TextResultKey: text}, nil
}

// DeclaresReadOnly reports whether the server this session is connected to
// advertises the named tool with MCP's read-only annotation, and whether it
// advertises the tool at all.
//
// It is the one thing the platform knows about a tool no classification rule
// names: an MCP gateway connection proxies whatever its upstream serves, under
// names the upstream chose, and the upstream's own ReadOnlyHint travels with
// the tool onto this server's listing. The draft's write barrier takes that
// statement rather than refusing every proxied tool (#1664).
//
// The listing is the SESSION's, so it is already filtered to what this run may
// see. The annotation is a plain bool in the protocol, so "declared false" and
// "declared nothing" are one value; only true is a statement, which is why it
// is the only value that answers read.
func (c *SessionCaller) DeclaresReadOnly(ctx context.Context, name string) (readOnly, known bool) {
	for tool, err := range c.session.Tools(ctx, nil) {
		if err != nil {
			// A listing this session cannot read leaves every tool
			// unclassified, which is the same answer as a tool that declares
			// nothing: the caller's deny-by-default decides.
			return false, false
		}
		if tool.Name == name {
			return tool.Annotations != nil && tool.Annotations.ReadOnlyHint, true
		}
	}
	return false, false
}

// firstText returns the first text block of a FAILED tool result, or a
// placeholder, so a refusal always reaches the author as a sentence.
func firstText(res *mcp.CallToolResult) string {
	if text := textOf(res); text != "" {
		return text
	}
	return "the tool returned an error with no details"
}

// textOf returns the first non-empty text block of a tool result, or "". It is
// the success path's reading: a result that carried no text carried no text,
// and saying so with an empty string is the only honest answer.
func textOf(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok && tc.Text != "" {
			return tc.Text
		}
	}
	return ""
}

// RefusalError is a tool call that failed with the platform's structured error
// envelope ({code, category, message, hint, retry_after_seconds}), returned by
// a Caller as the error so the engine can read the refusal as data. Its Error
// text is what the script would have been handed before the envelope was read:
// the result's own text, so a failure the engine does not absorb reaches the
// author in the tool's words.
//
// The engine waits on a rate_limited refusal, and reads Retryable on every
// other one: a refusal its tool classified as temporary (mcp-trino's
// trino_query_failed, #2032) ends a run as the upstream's rather than the
// script's.
type RefusalError struct {
	Code       string
	RetryAfter time.Duration
	// Text is the result's own text, what Error returns.
	Text string
	// Retryable is the envelope's retryable: the tool says the same call made
	// later is expected to succeed.
	Retryable bool
	// Envelope is the whole structuredContent.error object as the tool wrote
	// it, decoded from JSON: what platform.query(..., on_error = "return")
	// hands the script, and what a recording keeps.
	Envelope map[string]any
	// Stored is true when Text is what may be stored of a failure whose own
	// message may not be (#3183): the connection does not keep what callers
	// send, and an upstream's message can repeat it. The envelope still carries
	// the message, for a script that asks with on_error = "return".
	Stored bool
}

// NewRefusal is the refusal a recorded or declared failure answers with: text
// is what Error returns, and env is the envelope it carried.
func NewRefusal(text string, env map[string]any) *RefusalError {
	refusal := &RefusalError{Text: text, Envelope: env}
	refusal.Code, _ = env["code"].(string)
	refusal.Retryable, _ = env["retryable"].(bool)
	// The envelope arrives decoded from JSON, so the integer is a float64.
	if secs, ok := env["retry_after_seconds"].(float64); ok && secs > 0 {
		refusal.RetryAfter = time.Duration(secs * float64(time.Second))
	}
	return refusal
}

// Error returns the refusal's text as the tool wrote it.
func (r *RefusalError) Error() string { return r.Text }

// codeToolError is the code of a failure whose tool gave it none.
const codeToolError = "tool_error"

// keyMessage is an envelope's text.
const keyMessage = "message"

// storedAs is a failure whose message may not be stored: stored is its text,
// and the message the tool gave is in the envelope alone.
func storedAs(stored, message string, env map[string]any) *RefusalError {
	whole := map[string]any{"code": codeToolError, keyMessage: message}
	maps.Copy(whole, env)
	refusal := NewRefusal(stored, whole)
	refusal.Stored = true
	return refusal
}

// storedRefusal is storedAs for a call the protocol itself refused, nil for an
// error that may be stored as it is.
func storedRefusal(err error) *RefusalError {
	stored := callargs.StoredFailure(err)
	if stored == "" {
		return nil
	}
	return storedAs(stored, err.Error(), nil)
}

// refusalError turns a failed tool result into the error a Caller returns: a
// *RefusalError when the result carries the structured envelope, and a plain
// error carrying the result's text when it does not (a tool that predates the
// contract, or an upstream whose refusal was proxied verbatim).
func refusalError(res *mcp.CallToolResult) error {
	text := firstText(res)
	sc, _ := res.StructuredContent.(map[string]any)
	env, ok := sc["error"].(map[string]any)
	if stored, _ := res.Meta[callargs.MetaFailure].(string); stored != "" {
		return storedAs(stored, text, env)
	}
	if !ok {
		return errors.New(text)
	}
	if code, _ := env["code"].(string); code == "" {
		return errors.New(text)
	}
	return NewRefusal(text, env)
}
