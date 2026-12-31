package middleware

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/personaname"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

const (
	// defaultSessionID is the per-process session sentinel used by the stdio
	// transport (one logical client per process). HTTP requests that cannot
	// produce a real session ID get an empty SessionID instead, never the
	// stdio sentinel. Stateless HTTP callers have no session by definition,
	// so accumulating provenance, gate state, or dedup state across their
	// calls would either be meaningless (one-shot calls) or pool unrelated
	// callers into a shared bucket. Empty triggers the existing
	// ProvenanceTracker.Record empty-skip and is documented as null in the
	// audit schema.
	defaultSessionID = "stdio"

	// transportStdio is the cfg.Transport value that legitimately reuses
	// defaultSessionID. Anything else (http, sse) clears the sentinel.
	transportStdio = "stdio"

	// methodToolsCall is the MCP method name for tool invocations.
	methodToolsCall = "tools/call"

	// logKeyTool is the slog key for tool name in log messages.
	logKeyTool = "tool"

	// sourceMCP identifies tool calls that arrived over a real MCP transport
	// (stdio or HTTP/SSE), i.e. agents.
	sourceMCP = mcpcontext.SourceMCP
)

// Exported source constants for callers that need to tag their context with
// a non-default audit source. Four values cover the tool-invocation paths:
//
//   - SourceMCP:    real MCP transport (stdio or HTTP/SSE). Agents.
//   - SourceAdmin:  admin REST API + in-memory MCP shim. Portal-driven runs.
//   - SourceREST:   gateway REST shim + in-memory MCP shim. NiFi / cronjobs.
//   - SourceScript: a managed script's host bindings + in-memory MCP shim.
//
// Operators filter audit_logs by `source` to separate these populations
// without having to know which user IDs belong to which class of caller.
//
// A source is a LABEL, never an authority: it records how a call arrived so
// audit can separate populations and so the stateless shims can be exempted
// from gates they structurally cannot satisfy. Every one of these paths is
// authenticated and authorized by the same middleware on the same terms; a
// script's calls carry the identity of the principal the run belongs to, and
// tagging them SourceScript grants nothing.
const (
	SourceMCP    = sourceMCP
	SourceAdmin  = "admin"
	SourceREST   = "rest"
	SourceScript = mcpcontext.SourceScript
)

// Error categories for structured error handling and audit queries.
const (
	ErrCategoryAuth     = "authentication_failed"
	ErrCategoryAuthz    = "authorization_denied"
	ErrCategoryDeclined = "user_declined"
)

// PlatformError is a categorized, self-describing error for structured audit
// and agent-facing handling. Code is a stable machine-readable identifier
// (snake_case, e.g. "missing_required_parameter"); Category is the broad class
// an agent branches on (see the ErrCategory* constants); Hint is the corrective
// action the caller can take. Code and Hint are optional for backward
// compatibility; errors carrying only Category + Message still work and are
// enriched to the full contract by MCPErrorContractMiddleware.
type PlatformError struct {
	Category string
	Message  string
	Code     string
	Hint     string
	// RetryAfterSeconds is the interval after which the same call is expected
	// to be admitted, for a refusal that is a matter of timing rather than of
	// the call itself (a rate-limit refusal). Zero means the error carries no
	// such interval and is omitted from the envelope.
	RetryAfterSeconds int
}

// Error implements the error interface. It returns the bare message so audit
// and logging keep their existing shape; the agent-facing text (with code and
// hint) is built by BuildErrorResult.
func (e *PlatformError) Error() string { return e.Message }

// ErrorCategory implements CategorizedError.
func (e *PlatformError) ErrorCategory() string { return e.Category }

// ErrorCode returns the stable machine-readable code, or "" if unset.
func (e *PlatformError) ErrorCode() string { return e.Code }

// ToolCallConfig holds configuration for MCPToolCallMiddleware.
type ToolCallConfig struct {
	Transport       string                  // "stdio" or "http"
	AdminPersona    string                  // persona name that grants platform admin
	WorkflowTracker *SessionWorkflowTracker // optional workflow tracker
	SessionResolver *SessionResolver        // optional explicit session-handle resolver (#792)
	PurposeResolver *PurposeResolver        // optional purpose-argument resolver (#1317)
	// ConnectionCatchUp puts the connection a call names into service when this
	// process does not serve it (#1757). Optional; nil leaves a call answered
	// from the connections this process holds.
	ConnectionCatchUp connectionCatchUp
	// ToolRegistered reports whether a name the toolkit lookup does not know
	// is a tool the server registers all the same (the platform's own tools:
	// platform_info, search, ...). It decides whether a call records under
	// its own tool label or under observability.ToolLabelUnregistered
	// (#1892). Optional; nil treats every name the lookup misses as
	// unregistered.
	ToolRegistered func(name string) bool
}

// connectionCatchUp takes on a connection saved through another replica, which
// this process holds a row for and nothing else until the reload bus delivers
// the announcement of that save. A call naming such a connection would
// otherwise be refused as a call against a connection that does not exist.
//
// The interface is unexported while the field it types is exported, which is
// deliberate: any value with this method can be assigned from outside the
// package, and naming the interface in the public API would commit this
// package to a contract that belongs to the composition root.
type connectionCatchUp interface {
	TakeOn(ctx context.Context, kind, name string)
}

// MCPToolCallMiddleware creates MCP protocol-level middleware that intercepts
// tools/call requests and enforces authentication and authorization.
//
// This middleware runs at the MCP protocol level, intercepting all incoming
// requests before they reach tool handlers. For tools/call requests, it:
// 1. Extracts the tool name from the request
// 2. Creates a PlatformContext with the tool information
// 3. Looks up toolkit metadata (kind, name, connection)
// 4. Runs authentication to identify the user
// 5. Runs authorization to check if the user can access the tool
// 6. Either proceeds with the call or returns an access denied error
//
// The toolkitLookup parameter is optional; if nil, toolkit metadata won't be populated.
func MCPToolCallMiddleware(authenticator Authenticator, authorizer Authorizer, toolkitLookup ToolkitLookup, cfg ToolCallConfig) mcp.Middleware {
	tracker := cfg.WorkflowTracker
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			// Only intercept tools/call requests
			if method != methodToolsCall {
				return next(ctx, method, req)
			}

			// Extract tool name from request params
			toolName, err := extractToolName(req)
			if err != nil {
				return nil, newInvalidParamsError(fmt.Sprintf("invalid request: %v", err))
			}

			// Fill in the platform context. The observers outer to this
			// middleware have usually attached it already, so what is written
			// here (the identity, the persona, a refusal) is what they read
			// after the call returns (#1892); alone, this creates it.
			ctx, pc := ensurePlatformContext(ctx, req)
			pc.claimedFor = req
			pc.ToolName = toolName
			pc.SessionID = resolveSessionID(ctx, req, cfg.Transport)
			pc.Transport = cfg.Transport
			pc.Source = resolveSource(ctx)
			// A portal-initiated run (admin source, issue #859) and a managed
			// script run (script source, #1283) both drive a fresh in-memory MCP
			// session, so they carry no transport session identity of their own.
			// Mint one here so the run is attributable and its search-first gate,
			// provenance, and dedup state key on the isolated run rather than on
			// the operating user's own scope.
			//
			// The guard is "does not already carry a run id", NOT "has no session
			// id at all": on a stdio deployment resolveSessionID hands back the
			// per-process "stdio" sentinel rather than "", so an emptiness test
			// would leave every script run on that deployment sharing the one
			// scope a stdio agent also falls back to. A caller that mints its own
			// run id first (the script layer does, so one run is one session
			// across all its calls) is recognized by its prefix and kept.
			//
			// Best-effort: on the (astronomically unlikely) RNG failure the run
			// proceeds with an empty session id, which DiscoveryScopeKey routes to
			// the empty, ungateable scope (never the user's scope), so isolation
			// holds regardless.
			if isIsolatedRunSource(pc.Source) && !pkgsession.IsRunID(pc.SessionID) {
				runID, gerr := mintIsolatedRunSessionID(pc.Source)
				if gerr != nil {
					slog.WarnContext(ctx, "isolated run session id generation failed; run will record an empty session id",
						"source", pc.Source, logKeyError, gerr)
				}
				pc.SessionID = runID
			}
			ctx = buildToolCallContext(ctx, req, pc, toolkitLookup, toolName)
			if pc.ToolUnregistered && cfg.ToolRegistered != nil && cfg.ToolRegistered(toolName) {
				pc.ToolUnregistered = false
			}

			// Authenticate and authorize
			return authenticateAndAuthorize(ctx, method, req, next, authParams{
				authenticator:   authenticator,
				authorizer:      authorizer,
				pc:              pc,
				toolName:        toolName,
				adminPersona:    cfg.AdminPersona,
				workflowTracker: tracker,
				sessionResolver: cfg.SessionResolver,
				purposeResolver: cfg.PurposeResolver,
				catchUp:         cfg.ConnectionCatchUp,
			})
		}
	}
}

// buildToolCallContext enriches the context with session, progress, toolkit
// metadata, connection override, and auth token bridging for a tool call.
func buildToolCallContext(ctx context.Context, req mcp.Request, pc *PlatformContext, toolkitLookup ToolkitLookup, toolName string) context.Context {
	ctx = WithPlatformContext(ctx, pc)
	// Mirror the resolved source where a toolkit can read it without
	// importing this package (which would form a cycle): the api-gateway
	// holds a model's call to an inline budget and a script's call not.
	ctx = mcpcontext.WithSource(ctx, pc.Source)

	// Store ServerSession and progress token in context for
	// progress notifications and client logging.
	if ss := extractServerSession(req); ss != nil {
		ctx = withServerSession(ctx, ss)
	}
	if pt := extractProgressToken(req); pt != nil {
		ctx = withProgressToken(ctx, pt)
	}

	// Populate toolkit metadata (kind, name, default-or-resolved connection).
	resolved := populateToolkitMetadata(pc, toolkitLookup, toolName)

	// Override connection from request arguments for accurate audit logging.
	// With multi-connection toolkits that route by request arg (trino, s3),
	// the toolkit's Connection() returns the default and the
	// actual connection comes from the "connection" argument.
	//
	// SKIP this override when the registry already resolved the connection
	// via ConnectionResolver — toolkits like the gateway route by tool-name
	// prefix, so a caller-supplied "connection" arg either is meaningless
	// or is an audit-spoofing attempt.
	if !resolved {
		if connFromArgs := extractConnectionArg(req); connFromArgs != "" {
			pc.Connection = connFromArgs
		}
	}

	// Bridge auth token from Streamable HTTP per-request headers.
	return bridgeAuthToken(ctx, req)
}

// populateToolkitMetadata fills PlatformContext toolkit fields from the lookup.
// Returns true when the lookup's Connection came from a ConnectionResolver
// (per-tool routing) so the caller can skip the args-override path.
func populateToolkitMetadata(pc *PlatformContext, lookup ToolkitLookup, toolName string) bool {
	if lookup == nil {
		return false
	}
	match := lookup.GetToolkitForTool(toolName)
	if match.Found {
		pc.ToolkitKind = match.Kind
		pc.ToolkitName = match.Name
		pc.Connection = match.Connection
		return match.ConnectionResolved
	}
	pc.ToolUnregistered = true
	return false
}

// bridgeAuthToken extracts auth tokens from Streamable HTTP RequestExtra headers
// into the context. SSE sets the token via HTTP middleware on the initial GET;
// Streamable HTTP provides headers in RequestExtra on every POST.
// MCPAuthGateway also bridges tokens at the HTTP level so they propagate via
// the connection context; this function acts as a fallback.
//
// Intentionally silent on the no-op paths (token already present, no
// extra headers, no token in headers). Those fire on every request and
// produced uncorrelated noise that drowned out the audit trail; the
// downstream authenticator emits "no token found in context" when the
// outcome actually matters.
func bridgeAuthToken(ctx context.Context, req mcp.Request) context.Context {
	if GetToken(ctx) != "" {
		return ctx
	}
	extra := req.GetExtra()
	if extra == nil || extra.Header == nil {
		return ctx
	}
	if token := extractBearerOrAPIKey(extra.Header); token != "" {
		return WithToken(ctx, token)
	}
	return ctx
}

// authParams groups authentication and authorization parameters.
type authParams struct {
	authenticator   Authenticator
	authorizer      Authorizer
	pc              *PlatformContext
	toolName        string
	adminPersona    string
	workflowTracker *SessionWorkflowTracker
	sessionResolver *SessionResolver
	purposeResolver *PurposeResolver
	catchUp         connectionCatchUp
}

// authenticateAndAuthorize runs authentication and authorization, returning
// the next handler result or an error result.
func authenticateAndAuthorize(
	ctx context.Context, method string, req mcp.Request,
	next mcp.MethodHandler,
	params authParams,
) (mcp.Result, error) {
	// Check for pre-authenticated user first (e.g. admin tool calls where
	// the HTTP middleware already validated the browser session cookie).
	userInfo := GetPreAuthenticatedUser(ctx)
	if userInfo != nil {
		slog.DebugContext(ctx, "using pre-authenticated user",
			logKeyTool, params.toolName,
			"user_id", userInfo.UserID,
			"auth_type", userInfo.AuthType,
		)
	} else {
		var err error
		userInfo, err = params.authenticator.Authenticate(ctx)
		if err != nil {
			slog.WarnContext(ctx, "tool call authentication failed",
				logKeyTool, params.toolName,
				"request_id", params.pc.RequestID,
				"error", err.Error(),
			)
			// A transient validation-unavailable failure (e.g. the OIDC JWKS
			// endpoint is unreachable) is a server-side outage, not a credential
			// problem: report it as retryable so a valid caller is not misdirected
			// to re-authenticate. The HTTP gate fails open on the same signal, but
			// tool calls still cannot be authorized until the dependency recovers.
			if errors.Is(err, ErrValidationUnavailable) {
				return BuildErrorResult(NewToolError(
					CodeFeatureUnavailable, ErrCategoryUnavailable,
					"authentication temporarily unavailable: "+err.Error(),
					"What validates your credentials (the identity provider, or the platform's own database for an API key) could not be reached. This is a transient server-side condition, not a problem with your credentials. Retry shortly.",
				)), nil
			}
			return BuildErrorResult(NewToolError(
				CodeUnauthenticated, ErrCategoryAuth,
				"authentication failed: "+err.Error(),
				"Provide valid credentials (a Bearer token or API key) and retry. This is an identity problem, not a platform outage.",
			)), nil
		}
	}

	if userInfo != nil {
		params.pc.UserID = userInfo.UserID
		params.pc.UserEmail = userInfo.Email
		params.pc.OnBehalfOfEmail = userInfo.OnBehalfOf
		params.pc.OnBehalfOfSub = userInfo.OnBehalfOfSub
		params.pc.SignedInEmail, params.pc.SignedInSubject = userInfo.SignedInEmail, userInfo.SignedInSubject
		params.pc.UserClaims = userInfo.Claims
		params.pc.Roles = userInfo.Roles
		params.pc.AuthType = userInfo.AuthType
		params.pc.APIKeyName, params.pc.APIKeyID = userInfo.APIKeyName, userInfo.APIKeyID
		params.pc.EndpointEmail = userInfo.EndpointEmail
		params.pc.Purpose = userInfo.Purpose
	}

	authorized, personaName, reason := params.authorizer.IsAuthorized(ctx, params.pc.UserID, params.pc.Roles, params.toolName, params.pc.Connection)
	params.pc.Authorized = authorized
	params.pc.PersonaName = personaName
	// An external persona is authorized for no tool (#2092), so an
	// authorized call under the administrator's name is the administrator,
	// which is what Registry.AdminRule decides everywhere else (#2257).
	params.pc.IsAdmin = authorized && personaname.Holds(personaName, params.adminPersona)
	if by, ok := params.authorizer.(allowedByNamer); ok && authorized && personaName != personaname.Primary(personaName) {
		params.pc.AllowedBy = by.AllowedByName(personaName, params.toolName, params.pc.Connection)
	}
	if !authorized {
		params.pc.DenialReason = denialReason(personaName, reason)
		slog.WarnContext(ctx, "tool call authorization denied",
			logKeyTool, params.toolName,
			"user_id", params.pc.UserID,
			"roles", params.pc.Roles,
			"persona", personaName,
			"reason", reason,
			"request_id", params.pc.RequestID,
		)
		return BuildErrorResult(NewToolError(
			CodeUnauthorized, ErrCategoryAuthz,
			"not authorized: "+reason,
			authzHint(personaName, params.toolName),
		)), nil
	}

	authType := ""
	if userInfo != nil {
		authType = userInfo.AuthType
	}
	slog.DebugContext(ctx, "tool call authorized",
		"tool", params.toolName,
		"user_id", params.pc.UserID,
		"roles", params.pc.Roles,
		"persona", personaName,
		"auth_type", authType,
		"request_id", params.pc.RequestID,
	)

	// Resolve and enforce the explicit session handle (#792). This runs after
	// authentication (so pc.UserID is available for the same-identity check),
	// updates pc.SessionID to the validated handle, strips the session_id
	// argument before the handler sees it, and short-circuits a handle-less
	// gated call with SESSION_REQUIRED before it is recorded or executed.
	if errResult := params.sessionResolver.resolve(ctx, req, params.pc, params.toolName); errResult != nil {
		return errResult, nil
	}

	// Take the stated purpose off the request and record it on the platform
	// context for audit (#1317). It runs after the session resolver because its
	// refusal is conditioned on pc.SessionHandleThreaded, which that resolver
	// sets, and before the workflow tracker so a refused call is not recorded as
	// a step the agent took.
	if errResult := params.purposeResolver.resolve(req, params.pc, params.toolName); errResult != nil {
		return errResult, nil
	}

	// Record tool call for workflow tracking (after successful auth, so the
	// user identity is resolved). Keyed on DiscoveryScopeKey (user-first), not
	// the raw session ID, so discovery survives clients that open a new session
	// per tool call.
	if params.workflowTracker != nil {
		params.workflowTracker.RecordToolCall(ctx, params.pc.DiscoveryScopeKey(), params.toolName)
	}

	// After the session resolver, whose validated handle is the session a write
	// made by this call is recorded against.
	ctx = stampProducer(ctx, params.pc)
	// Each tool call is a call of its own, one made inside a run too.
	ctx = producedby.InCall(ctx, params.pc.RequestID)
	// Mirror the resolved persona where a toolkit can read it without importing
	// this package (which would form a cycle). It is stamped here rather than in
	// buildToolCallContext because the authorizer resolves the name a few lines
	// above; before that it is empty. The api-gateway's outbound metric labels
	// every upstream call with it, which is what separates an automated
	// principal's traffic from an analyst's on a shared connection (#1615).
	ctx = mcpcontext.WithPersona(ctx, params.pc.PersonaName)
	ctx = withCaller(ctx, params.pc)

	// Put the named connection into service if this process does not serve it
	// yet (#1757). It runs after authorization, so a caller who may not reach a
	// connection cannot make this process read the store for it, and before the
	// handler, which is what would otherwise refuse a connection that is saved.
	// A connection this process already serves costs one map lookup.
	if params.catchUp != nil {
		params.catchUp.TakeOn(ctx, params.pc.ToolkitKind, params.pc.Connection)
	}
	return next(ctx, method, req)
}

// stampProducer names, for every write this call goes on to make, what produced
// it (#1569). The portal asset and managed-resource write funnels read the
// producer off the context, so it is resolved once here rather than at each of
// them.
//
// A producer already on the context is left alone. A managed-script run stamps
// its own script id where it opens its session, which is the identity that
// survives a rename; this middleware runs inside that and knows only the
// script:<name> principal, which does not.
//
// Otherwise the producer is the session the call was made in. A session is what
// a reader can open and follow, and it names the person on its own page, so an
// agent's save is filed under the session rather than under both. A call with
// no session at all -- which resolveSessionID makes rare -- is filed under the
// caller.
func stampProducer(ctx context.Context, pc *PlatformContext) context.Context {
	if producedby.Has(ctx) || pc == nil {
		return ctx
	}
	if pc.SessionID != "" {
		return producedby.With(ctx, producedby.Producer{
			Kind: producedby.KindSession,
			ID:   pc.SessionID,
		})
	}
	return producedby.With(ctx, producedby.Producer{
		Kind:  producedby.KindPerson,
		ID:    pc.UserID,
		Label: pc.UserEmail,
	})
}

// extractSessionID extracts the session ID from a request.
// For Streamable HTTP transport, this is the Mcp-Session-Id header value.
// For stdio/SSE transport, it falls back to a constant defaultSessionID so that
// all calls within the same process share a single implicit session.
func extractSessionID(req mcp.Request) (id string) {
	id = defaultSessionID
	if req == nil {
		return id
	}
	// GetSession() may return a typed nil *ServerSession wrapped in the
	// Session interface, which passes the != nil check but panics on
	// method calls. Guard with recover for safety.
	defer func() {
		if r := recover(); r != nil {
			id = defaultSessionID
		}
	}()
	if session := req.GetSession(); session != nil {
		if sid := session.ID(); sid != "" {
			return sid
		}
	}
	return id
}

// resolveSessionID picks the most accurate session identifier we can find
// for the request, in order of preference:
//
//  1. The SDK's propagated session ID (Streamable HTTP Mcp-Session-Id header).
//  2. The AwareHandler session ID stashed by the initialize hook (covers
//     SSE and stateless HTTP that issue initialize but don't surface a
//     session through the SDK request).
//  3. For HTTP transport with neither of the above, the empty string.
//     The stdio sentinel previously leaked into stateless HTTP, pooling
//     every caller into one shared provenance bucket (and one shared
//     session-gate, dedup, and workflow-tracker bucket).
//     ProvenanceTracker.Record skips empty session IDs by design; the
//     audit schema documents empty as null. Stateless HTTP callers
//     simply do not accumulate session-scoped state, which is correct
//     because they do not have a session.
//  4. The stdio sentinel for the actual stdio transport (one logical
//     client per process), the original design contract.
func resolveSessionID(ctx context.Context, req mcp.Request, transport string) string {
	sid := extractSessionID(req)
	if sid != defaultSessionID {
		return sid
	}
	if awareID := pkgsession.AwareSessionID(ctx); awareID != "" {
		return awareID
	}
	if transport != "" && transport != transportStdio {
		return ""
	}
	return sid
}

// resolveSource returns the audit source for the current tool call. It honors
// a WithSource override stored on the context, used by the gateway REST shim
// to mark calls it originated as "rest" rather than "mcp". When no override
// is set, the source defaults to "mcp" (a real MCP transport).
func resolveSource(ctx context.Context) string {
	if s := GetSource(ctx); s != "" {
		return s
	}
	return sourceMCP
}

// extractToolName extracts the tool name from a tools/call request.
func extractToolName(req mcp.Request) (string, error) {
	params := req.GetParams()
	if params == nil {
		return "", errors.New("missing params")
	}

	callParams, ok := params.(*mcp.CallToolParamsRaw)
	if !ok {
		return "", fmt.Errorf("unexpected params type: %T", params)
	}

	// Check if the pointer itself is nil (type assertion can succeed with nil pointer)
	if callParams == nil {
		return "", errors.New("missing params")
	}

	if callParams.Name == "" {
		return "", errors.New("missing tool name")
	}

	return callParams.Name, nil
}

// newInvalidParamsError creates a JSON-RPC error with CodeInvalidParams.
// Used for malformed requests (e.g., missing tool name or wrong params type)
// which are genuine protocol-level errors rather than tool-level failures.
func newInvalidParamsError(msg string) *jsonrpc.Error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: msg}
}

// CategorizedError is implemented by errors that carry a category for audit.
type CategorizedError interface {
	error
	ErrorCategory() string
}

// ErrorCategory extracts the error category from a categorized error.
// Returns an empty string if the error is not categorized.
func ErrorCategory(err error) string {
	var ce CategorizedError
	if errors.As(err, &ce) {
		return ce.ErrorCategory()
	}
	return ""
}

// extractBearerOrAPIKey extracts an auth token from HTTP headers.
// It checks the Authorization header for a Bearer token first,
// then falls back to the X-API-Key header.
func extractBearerOrAPIKey(h http.Header) string {
	if authHeader := h.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimPrefix(authHeader, "Bearer ")
	}
	return h.Get("X-API-Key")
}

// extractServerSession extracts the ServerSession from an MCP Request.
// Uses the same defensive pattern as extractSessionID to guard against
// typed-nil panics from GetSession().
func extractServerSession(req mcp.Request) (ss *mcp.ServerSession) {
	if req == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			ss = nil
		}
	}()
	session := req.GetSession()
	if session == nil {
		return nil
	}
	ss, _ = session.(*mcp.ServerSession)
	return ss
}

// extractProgressToken extracts the progress token from an MCP Request.
// Returns nil if the request has no progress token.
// Uses defer/recover to guard against typed-nil panics from getProgressToken.
func extractProgressToken(req mcp.Request) (token any) {
	if req == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			token = nil
		}
	}()
	params := req.GetParams()
	if params == nil {
		return nil
	}
	// getProgressToken is on RequestParams, not Params.
	rp, ok := params.(mcp.RequestParams)
	if !ok {
		return nil
	}
	return rp.GetProgressToken()
}

// generateRequestID creates a cryptographically secure request ID.
func generateRequestID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// Fallback to timestamp-based ID if crypto/rand fails
		return fmt.Sprintf("req-%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("req-%x", b)
}

// extractConnectionArg extracts the "connection" field from tool call arguments.
// Returns an empty string if the request has no connection argument.
func extractConnectionArg(req mcp.Request) string {
	if req == nil {
		return ""
	}
	params := req.GetParams()
	if params == nil {
		return ""
	}
	callParams, ok := params.(*mcp.CallToolParamsRaw)
	if !ok || callParams == nil || len(callParams.Arguments) == 0 {
		return ""
	}
	var args map[string]any
	if err := json.Unmarshal(callParams.Arguments, &args); err != nil {
		return ""
	}
	conn, _ := args["connection"].(string)
	return conn
}

// denialReason classes an authorizer refusal for mcp_tool_call_denials_total
// (#1898): no persona resolved for the caller, the persona's connection rules,
// or its tool rules. The authorizer's reason text is free-form, so the class is
// read from its fixed connection prefix rather than carried as a label.
func denialReason(personaName, reason string) string {
	switch {
	case personaName == "":
		return opsobs.DenialNoPersona
	case strings.HasPrefix(reason, "connection not allowed"):
		return opsobs.DenialConnectionDenied
	default:
		return opsobs.DenialToolDenied
	}
}

// withCaller mirrors the authenticated identity where a toolkit can read it,
// for the reason WithPersona does: a connection that acts as its caller and
// is served inside this process hands it to the platform's own HTTP API when
// the call carries no token to forward, as a managed script's run does
// (#2086). The shared identities of an anonymous or unauthenticated
// deployment are no one, so they are not recorded.
func withCaller(ctx context.Context, pc *PlatformContext) context.Context {
	if pc.AuthType == AuthTypeAnonymous || pc.AuthType == AuthTypeNoop {
		return ctx
	}
	return mcpcontext.WithCaller(ctx, mcpcontext.Caller{
		UserID: pc.UserID, Email: pc.UserEmail, Roles: pc.Roles,
		AuthType: pc.AuthType, Claims: pc.UserClaims, IsAdmin: pc.IsAdmin,
	})
}

// allowedByNamer is an authorizer that can say which of the personas a
// caller holds allowed a call (#2882).
type allowedByNamer interface {
	AllowedByName(personaName, toolName, connectionName string) string
}
