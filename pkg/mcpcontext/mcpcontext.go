// Package mcpcontext provides context helpers for MCP session state.
// These are in a separate package to avoid import cycles between
// middleware and toolkit packages.
package mcpcontext

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// contextKey is a private type for context keys.
type contextKey int

const (
	serverSessionKey contextKey = iota
	progressTokenKey
	authTokenKey
	sourceKey
	personaKey
	resultBudgetKey
	callerKey
)

// SourceScript labels a call arriving from a managed script's host
// bindings. It is defined here, rather than in pkg/middleware alongside
// the other source labels, so a toolkit can recognize it without
// importing middleware (which would form an import cycle); middleware's
// SourceScript is this constant.
const SourceScript = "script"

// AuthTypeScript is the AuthType of a Caller that is a managed script. It is
// defined here for the reason SourceScript is; middleware's is this constant.
const AuthTypeScript = "script"

// WithServerSession adds a ServerSession to the context.
func WithServerSession(ctx context.Context, ss *mcp.ServerSession) context.Context {
	return context.WithValue(ctx, serverSessionKey, ss)
}

// GetServerSession retrieves the ServerSession from the context.
func GetServerSession(ctx context.Context) *mcp.ServerSession {
	ss, _ := ctx.Value(serverSessionKey).(*mcp.ServerSession)
	return ss
}

// WithProgressToken adds a progress token to the context.
func WithProgressToken(ctx context.Context, token any) context.Context {
	return context.WithValue(ctx, progressTokenKey, token)
}

// GetProgressToken retrieves the progress token from the context.
func GetProgressToken(ctx context.Context) any {
	return ctx.Value(progressTokenKey)
}

// WithAuthToken stores the inbound authentication token (the bearer or
// API key that authenticated the MCP session) on the context. It lives
// here, rather than in pkg/middleware, so toolkit packages can read it
// without importing middleware (which would form an import cycle). The
// auth middleware writes it; the api-gateway toolkit reads it to forward
// the acting caller's identity on identity-passthrough connections.
func WithAuthToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, authTokenKey, token)
}

// GetAuthToken retrieves the inbound authentication token from the
// context, or "" when none was set.
func GetAuthToken(ctx context.Context) string {
	token, _ := ctx.Value(authTokenKey).(string)
	return token
}

// WithSource records how a call arrived, using the labels pkg/middleware
// defines. It lives here so a toolkit can vary on the caller without
// importing middleware. The tool-call middleware writes it from the
// PlatformContext it has just resolved; the api-gateway toolkit reads it
// to tell a managed script's call from a model's.
func WithSource(ctx context.Context, source string) context.Context {
	return context.WithValue(ctx, sourceKey, source)
}

// SourceMCP labels a call from an agent session over MCP. pkg/middleware's
// SourceMCP is this constant.
const SourceMCP = "mcp"

// CallSource is how the call on ctx arrived, for an audit event a tool or a
// layer writes itself (#2819): the source the tool-call middleware recorded,
// and SourceMCP when nothing recorded one. A literal source on such an event
// tagged a managed script's table registrations as agent calls.
func CallSource(ctx context.Context) string {
	if s := GetSource(ctx); s != "" {
		return s
	}
	return SourceMCP
}

// GetSource returns how the call arrived, or "" when nothing recorded it.
func GetSource(ctx context.Context) string {
	source, _ := ctx.Value(sourceKey).(string)
	return source
}

// WithPersona records the persona the call was authorized under. It lives
// here for the reason WithSource does: pkg/middleware imports the toolkit
// packages, so a toolkit cannot read the PlatformContext that already holds
// the name. The tool-call middleware writes it once the authorizer has
// resolved the persona; the api-gateway toolkit's instrumented transport
// reads it to label every outbound call with the principal that caused it
// (#1615).
func WithPersona(ctx context.Context, persona string) context.Context {
	return context.WithValue(ctx, personaKey, persona)
}

// GetPersona returns the persona the call was authorized under, or "" when
// nothing recorded it -- an outbound call made outside a tool call, such as
// a catalog refresh, or one assembled without the tool-call middleware.
func GetPersona(ctx context.Context) string {
	persona, _ := ctx.Value(personaKey).(string)
	return persona
}

// Caller is the identity a tool call was authenticated as: who the
// platform's own HTTP API should take a request for, when a connection
// that acts as its caller serves that request inside this process (#2086).
type Caller struct {
	UserID   string
	Email    string
	Roles    []string
	AuthType string
	Claims   map[string]any
	// IsAdmin is whether the caller's persona is the platform's admin
	// persona, which a toolkit that cannot import the middleware reads for
	// an administrator-only action (manage_schema apply, #2404).
	IsAdmin bool
}

// WithCaller records the identity the call was authenticated as. It lives
// here for the reason WithPersona does; the tool-call middleware writes it
// once authentication has resolved the caller.
func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey, c)
}

// GetCaller returns the identity the call was authenticated as, and false
// when nothing recorded one or it names no user.
func GetCaller(ctx context.Context) (Caller, bool) {
	c, ok := ctx.Value(callerKey).(Caller)
	return c, ok && c.UserID != ""
}

// WithResultBudget records the context budget the result of this call is
// held to: the most of a rendered tool result a model client is handed
// (#1878). Only a call from a model over MCP carries one; the result-budget
// middleware writes it before the handler runs, so a tool that assembles its
// result in pieces -- a page walk -- can stop at the budget rather than build
// a result the middleware then cuts.
func WithResultBudget(ctx context.Context, budget int) context.Context {
	return context.WithValue(ctx, resultBudgetKey, budget)
}

// ResultBudget returns the context budget recorded for this call, or zero
// when it has none: a REST, script or admin call, which is never fitted.
func ResultBudget(ctx context.Context) int {
	budget, _ := ctx.Value(resultBudgetKey).(int)
	return budget
}

// protocolVersionHeader is the header a 2026-07-28 client sends on every HTTP
// request, naming the revision it speaks.
const protocolVersionHeader = "Mcp-Protocol-Version"

// ProtocolVersion is the MCP revision the calling session speaks (#2008): the
// Mcp-Protocol-Version header an HTTP request carries, or the revision a
// session initialized with. Empty when neither is known.
func ProtocolVersion(req *mcp.CallToolRequest) string {
	if req == nil {
		return ""
	}
	if req.Extra != nil && req.Extra.Header != nil {
		if v := req.Extra.Header.Get(protocolVersionHeader); v != "" {
			return v
		}
	}
	if req.Session != nil {
		if ip := req.Session.InitializeParams(); ip != nil {
			return ip.ProtocolVersion
		}
	}
	return ""
}

type wholeToolListKey struct{}

// WithWholeToolList is ctx for a session opened inside this process whose
// tools/list leaves nothing out and replaces no description. No request can
// carry it.
func WithWholeToolList(ctx context.Context) context.Context {
	return context.WithValue(ctx, wholeToolListKey{}, true)
}

// WholeToolList reports whether ctx is one of WithWholeToolList.
func WholeToolList(ctx context.Context) bool {
	whole, _ := ctx.Value(wholeToolListKey{}).(bool)
	return whole
}
