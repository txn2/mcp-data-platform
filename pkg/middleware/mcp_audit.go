package middleware

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/auditredact"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/jsonwalk"
	"github.com/txn2/mcp-data-platform/internal/mcptask"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// redactedPlaceholder is the sentinel stored in place of a redacted argument
// value. It matches audit.SanitizeParameters' baseline sentinel so a redacted
// value looks the same whether it was caught by the configured redact_keys here
// or by the store adapter's built-in sensitive-key list.
const redactedPlaceholder = "[REDACTED]"

// auditParamPolicy governs how tool-call parameters are captured on audit
// events. It is applied in the middleware, before the event leaves the request
// path, so a redacted or dropped value is never enqueued or stored (issue #898).
type auditParamPolicy struct {
	// logParameters, when false, drops the whole Parameters map (stored null).
	logParameters bool
	// redactKeys holds lowercased top-level argument keys whose values are
	// replaced with redactedPlaceholder. Empty means no configured redaction.
	redactKeys map[string]struct{}
}

// defaultAuditParamPolicy is the policy applied when no options are supplied:
// parameters are captured and nothing is redacted.
func defaultAuditParamPolicy() auditParamPolicy {
	return auditParamPolicy{logParameters: true, redactKeys: map[string]struct{}{}}
}

// AuditOption configures MCPAuditMiddleware's parameter-capture policy.
type AuditOption func(*auditParamPolicy)

// WithParameterLogging controls whether tool-call arguments are captured on the
// audit event. When false, the event's Parameters field is stored as null
// (issue #898).
func WithParameterLogging(enabled bool) AuditOption {
	return func(p *auditParamPolicy) { p.logParameters = enabled }
}

// WithRedactKeys registers top-level argument keys whose values are replaced
// with "[REDACTED]" before the audit event is built. Matching is
// case-insensitive; nested keys are not matched, by design (issue #898).
// Keys are trimmed and lowercased so a stray space in the config (e.g.
// "password ") still redacts rather than silently storing the value verbatim.
func WithRedactKeys(keys []string) AuditOption {
	return func(p *auditParamPolicy) {
		for _, k := range keys {
			norm := strings.ToLower(strings.TrimSpace(k))
			if norm == "" {
				continue
			}
			p.redactKeys[norm] = struct{}{}
		}
	}
}

// applyParamPolicy enforces the parameter policy on freshly extracted
// arguments: it drops the whole map when parameter logging is disabled, and
// otherwise replaces the values of configured top-level keys (case-insensitive)
// with the redaction sentinel. The map is safe to mutate in place because
// extractMCPParameters returns a fresh map per call.
func applyParamPolicy(params map[string]any, policy auditParamPolicy) map[string]any {
	if !policy.logParameters {
		return nil
	}
	for k := range params {
		if _, ok := policy.redactKeys[strings.ToLower(k)]; ok {
			params[k] = redactedPlaceholder
		}
	}
	return params
}

// MCPAuditMiddleware creates MCP protocol-level middleware that logs tool calls
// for auditing purposes.
//
// This middleware intercepts tools/call requests and:
//  1. Attaches the PlatformContext (ensurePlatformContext) and records the
//     start time
//  2. Executes the chain below it: the auth middleware fills the context in,
//     and a refusal (authentication, authorization, a gate, the rate limit)
//     comes back as the result, so it is audited like any other call (#1892)
//  3. Builds an audit event with all captured information
//  4. Hands the event to the logger's Log call
//
// The middleware itself spawns no goroutine (issue #884, which replaced a
// per-call detached goroutine that grew without bound under a stalled store);
// how Log behaves depends on the configured delivery mode. With the default
// async writer (pkg/audit.AsyncWriter) Log enqueues and returns; while a burst
// has filled the queue it waits for room, for a bounded time (#3700).
// With the sync writer (audit.delivery: sync) Log performs the store write
// inline, so it blocks the tool call for up to the per-write timeout — this is
// the intended backpressure of the durable mode. Either writer bounds the write
// with its own timeout and never fails the tool call.
//
// Parameter capture is governed by the options: WithParameterLogging drops the
// Parameters field entirely, and WithRedactKeys masks named top-level argument
// values. Both are applied here, where the event is built, so a sensitive value
// never leaves the request path (issue #898).
func MCPAuditMiddleware(logger AuditLogger, opts ...AuditOption) mcp.Middleware {
	policy := defaultAuditParamPolicy()
	for _, opt := range opts {
		opt(&policy)
	}
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			// Only audit tools/call requests
			if method != methodToolsCall {
				return next(ctx, method, req)
			}

			ctx, pc := ensurePlatformContext(ctx, req)
			ctx, sent := auditredact.WithSecretNames(ctx)
			startTime := time.Now()
			write := func(pc *PlatformContext, result mcp.Result, err error, workEnded bool) {
				event := buildMCPAuditEvent(pc, auditCallInfo{
					Request:   req,
					Result:    result,
					Err:       err,
					StartTime: startTime,
					Duration:  time.Since(startTime),
				}, policy)
				event.Secrets, event.WorkEnded = sent.List(), workEnded
				logAuditEvent(ctx, logger, withholdArguments(ctx, result, redactEvent(ctx, event)))
			}

			// A call answered with a task (#2009) is recorded when the work
			// behind it ends, with what that work produced: the handle the
			// client was given says nothing about what the call did.
			ctx = mcptask.WithCompletion(ctx, func(done context.Context, result mcp.Result, err error) {
				write(cmp.Or(GetPlatformContext(done), pc), result, err, true)
			})

			result, err := next(ctx, method, req)
			if err == nil && mcptask.IsTask(result) {
				return result, nil
			}
			write(pc, result, err, false)
			return result, err
		}
	}
}

// redactEvent is event with the values ctx's redactor holds replaced, at any
// depth of its parameters and in its error (#2555): an endpoint request's
// cookie values a handler passed to a platform call. It is applied where the
// event is built, before anything that reads an event (the call catalog,
// lineage, the store) sees it.
func redactEvent(ctx context.Context, event AuditEvent) AuditEvent {
	red := auditredact.From(ctx)
	if red == nil {
		return event
	}
	if params, changed := jsonwalk.Strings(event.Parameters, red.String); changed {
		event.Parameters, _ = params.(map[string]any)
	}
	event.ErrorMessage = red.String(event.ErrorMessage)
	return event
}

// withholdArguments is event for a call on a connection that does not keep
// what callers send (#3183): its parameters are what internal/callargs keeps,
// and a failure is stored as its status, since an upstream's message can
// repeat the request. Who called, when, the connection, the outcome, the
// duration and the sizes are as they were. An input request's message is the
// platform's own words and stays.
func withholdArguments(ctx context.Context, result mcp.Result, event AuditEvent) AuditEvent {
	call := callargs.From(ctx)
	if call == nil {
		return event
	}
	event.ArgumentsNotKept = true
	facts, reported := event.Parameters[auditResultKey]
	if event.Parameters != nil {
		event.Parameters = maps.Clone(call.Row)
		if reported {
			event.Parameters[auditResultKey] = facts
		}
	}
	if !event.Success && !audit.Held(event.ErrorCategory) {
		callResult, _ := result.(*mcp.CallToolResult)
		event.ErrorMessage = call.Failure(callargs.UpstreamStatus(callResult))
	}
	return event
}

// logAuditEvent hands the event to the logger. context.Background is
// intentional: the async writer ignores this context, and the sync writer
// (which performs the store write inline) must not have its write canceled when
// the request ends — shutdown cancellation flows through the writer's Close,
// not the request context. Depending on delivery mode Log either enqueues
// (async) or writes inline within its per-write timeout (sync); neither fails
// the tool call.
func logAuditEvent(ctx context.Context, logger AuditLogger, event AuditEvent) {
	if err := logger.Log(context.Background(), event); err != nil {
		slog.ErrorContext(ctx, "failed to log audit event",
			"error", err,
			"tool", event.ToolName,
			"user_id", event.UserID,
			"request_id", event.RequestID,
		)
	}
}

// auditCallInfo groups the call-related parameters for building an audit event.
type auditCallInfo struct {
	Request   mcp.Request
	Result    mcp.Result
	Err       error
	StartTime time.Time
	Duration  time.Duration
}

// auditOutcome is what a call came to, as its audit event records it: whether
// it succeeded, and the category and message of one that did not.
func auditOutcome(err error, callResult *mcp.CallToolResult) (success bool, errorCategory, errorMsg string) {
	success = err == nil
	if err != nil {
		errorMsg = err.Error()
		errorCategory = ErrorCategory(err)
	} else if callResult != nil && callResult.IsError {
		success = false
		// Prefer the structured error's bare message (no code/hint suffix) so
		// the audit row stays terse; the self-describing text and structured
		// envelope are for the agent, not the audit log. Fall back to the
		// rendered text content for results that carry no stashed error.
		if getErr := callResult.GetError(); getErr != nil {
			errorMsg = getErr.Error()
			errorCategory = ErrorCategory(getErr)
		} else {
			errorMsg = extractMCPErrorMessage(callResult)
		}
	}

	// A result carrying input requests ran nothing: it asks the client to put
	// a confirmation to the person first (#2586). Recorded as its own outcome,
	// never as a success, so asset provenance and the call catalog do not
	// count a statement that never ran.
	if callResult != nil && len(callResult.InputRequests) > 0 {
		success = false
		errorCategory = audit.CategoryInputRequired
		errorMsg = "not run: waiting for the person to answer " + inputRequestIDs(callResult.InputRequests)
	}

	// Audit-outcome _meta override. Toolkits that proxy external
	// services (apigateway) set this on every result so the audit row
	// reflects the real upstream outcome rather than just "the MCP
	// tool returned." When present and not 'ok', it overrides the
	// IsError-derived success/category. Upstream 4xx/5xx come through
	// here even though IsError stays false (correct gateway wire
	// semantics: the gateway succeeded at proxying; the upstream
	// returned what it returned). See issue #432.
	//
	// The meta message takes precedence over the IsError-branch's
	// errorMsg because the IsError branch reads the full JSON-encoded
	// tool result text, which for the apigateway is a multi-field
	// JSON envelope ({"status":0,"duration_ms":...,"error":"..."}).
	// The meta message is the concise scrubbed error string the
	// toolkit explicitly stamped for audit consumption, preferable
	// for grep/dashboards.
	if outcome, message := readAuditOutcomeMeta(callResult); outcome != "" && outcome != observability.OutcomeOK {
		success = false
		errorCategory = outcome
		if message != "" {
			errorMsg = message
		}
	}
	return success, errorCategory, errorMsg
}

// buildMCPAuditEvent builds an audit event from the MCP request and response.
// The parameter policy governs whether and how the request arguments are
// captured on the event.
func buildMCPAuditEvent(pc *PlatformContext, info auditCallInfo, policy auditParamPolicy) AuditEvent {
	callResult, _ := info.Result.(*mcp.CallToolResult)
	success, errorCategory, errorMsg := auditOutcome(info.Err, callResult)

	// Extract parameters from request, then apply the capture policy
	// (drop-all or per-key redaction) before the values reach the event.
	params := applyParamPolicy(extractMCPParameters(info.Request), policy)
	// Facts a tool reports about the call's outcome (a page walk's page
	// count, issue #1535) are recorded under parameters.result. They are
	// not argument values, so the parameter policy does not apply.
	if facts := readAuditResultMeta(callResult); len(facts) > 0 {
		if params == nil {
			params = map[string]any{}
		}
		params[auditResultKey] = facts
	}

	if pc.Planned != "" {
		success, errorCategory = false, audit.CategoryPlanned
		errorMsg = "not made: the run recorded it for one approval"
		params = map[string]any{"planned": true, "connection": pc.Connection, "operation": pc.Planned}
	}

	chars, blocks := calculateResponseSize(info.Result, info.Err)
	reqChars := calculateRequestSize(info.Request)

	return AuditEvent{
		ID:                    pc.EventID,
		Timestamp:             info.StartTime,
		RequestID:             pc.RequestID,
		SessionID:             pc.SessionID,
		UserID:                pc.UserID,
		UserEmail:             pc.UserEmail,
		Persona:               pc.PersonaName,
		AllowedBy:             pc.AllowedBy,
		SignedInEmail:         pc.SignedInEmail,
		SignedInSubject:       pc.SignedInSubject,
		ToolName:              pc.ToolName,
		ToolkitKind:           pc.ToolkitKind,
		ToolkitName:           pc.ToolkitName,
		Connection:            pc.Connection,
		Purpose:               pc.Purpose,
		Parameters:            params,
		Success:               success,
		ErrorMessage:          errorMsg,
		ErrorCategory:         errorCategory,
		DurationMS:            info.Duration.Milliseconds(),
		ResponseChars:         chars,
		RequestChars:          reqChars,
		ContentBlocks:         blocks,
		Transport:             pc.Transport,
		Source:                pc.Source,
		EnrichmentApplied:     pc.EnrichmentApplied,
		EnrichmentTokensFull:  pc.EnrichmentTokensFull,
		EnrichmentTokensDedup: pc.EnrichmentTokensDedup,
		EnrichmentMode:        pc.EnrichmentMode,
		EnrichmentMatchKind:   pc.EnrichmentMatchKind,
		Authorized:            pc.Authorized,
		EventKind:             string(audit.EventKindForToolkit(pc.ToolkitKind)),
		CallSite:              scriptCallSite(pc, info.Request),
		Handlers:              pc.Handlers,
		FeedbackPrompt:        pc.FeedbackPrompt,
		KeyName:               pc.APIKeyName,
	}
}

// scriptCallSite is where in a managed script a call was made (#1907), which
// the script host sends in the request's _meta. It is read only on a script's
// own calls: any other caller's _meta says nothing the platform recorded.
func scriptCallSite(pc *PlatformContext, req mcp.Request) []string {
	if pc.Source != SourceScript || req == nil {
		return nil
	}
	params, ok := req.GetParams().(*mcp.CallToolParamsRaw)
	if !ok || params == nil {
		return nil
	}
	return scriptcallsite.FromMeta(params.Meta)
}

// extractMCPParameters extracts parameters from an MCP request.
func extractMCPParameters(req mcp.Request) map[string]any {
	if req == nil {
		return nil
	}
	params := req.GetParams()
	if params == nil {
		return nil
	}

	callParams, ok := params.(*mcp.CallToolParamsRaw)
	if !ok || callParams == nil {
		return nil
	}

	return extractArgumentsMap(callParams)
}

// calculateResponseSize computes the total character count and content block
// count from an MCP tool call result. Returns (0, 0) if err is non-nil or
// the result is not a CallToolResult.
func calculateResponseSize(result mcp.Result, err error) (chars, contentBlocks int) {
	if err != nil {
		return 0, 0
	}
	callResult, ok := result.(*mcp.CallToolResult)
	if !ok || callResult == nil {
		return 0, 0
	}

	total := 0
	for _, content := range callResult.Content {
		switch c := content.(type) {
		case *mcp.TextContent:
			total += len(c.Text)
		case *mcp.ImageContent:
			total += len(c.Data)
		case *mcp.AudioContent:
			total += len(c.Data)
		case *mcp.EmbeddedResource:
			// A fetched file travels here (#1657). Counting it is what keeps
			// the recorded response size honest about the largest results the
			// platform produces.
			if c.Resource != nil {
				total += len(c.Resource.Blob) + len(c.Resource.Text)
			}
		}
	}

	return total, len(callResult.Content)
}

// calculateRequestSize computes the character count of the request arguments.
func calculateRequestSize(req mcp.Request) int {
	if req == nil {
		return 0
	}
	params := req.GetParams()
	if params == nil {
		return 0
	}
	callParams, ok := params.(*mcp.CallToolParamsRaw)
	if !ok || callParams == nil {
		return 0
	}
	return len(callParams.Arguments)
}

// readAuditOutcomeMeta extracts the audit outcome and (optional)
// human-readable message from a CallToolResult's _meta map. Returns
// empty strings when the result is nil, the Meta is nil, the keys
// are absent, or the values are not strings, so the caller's check
// for outcome == "" cleanly skips the override path.
func readAuditOutcomeMeta(result *mcp.CallToolResult) (outcome, message string) {
	if result == nil || result.Meta == nil {
		return "", ""
	}
	outcome, _ = result.Meta[observability.MetaAuditOutcome].(string)
	message, _ = result.Meta[observability.MetaAuditOutcomeMessage].(string)
	return outcome, message
}

// auditResultKey is the parameters key the tool-reported outcome facts
// are recorded under.
const auditResultKey = "result"

// readAuditResultMeta extracts the outcome facts a tool stamped on its
// result's _meta for the audit row. nil when the result, its Meta, the
// key, or the map is absent.
func readAuditResultMeta(result *mcp.CallToolResult) map[string]any {
	if result == nil || result.Meta == nil {
		return nil
	}
	facts, _ := result.Meta[observability.MetaAuditResult].(map[string]any)
	return facts
}

// extractMCPErrorMessage extracts the error message from an MCP CallToolResult.
func extractMCPErrorMessage(result *mcp.CallToolResult) string {
	if result == nil || len(result.Content) == 0 {
		return ""
	}
	if textContent, ok := result.Content[0].(*mcp.TextContent); ok {
		return textContent.Text
	}
	return ""
}

// inputRequestIDs names the input requests a result carries, sorted, for the
// audit row of a call that is waiting on them.
func inputRequestIDs(requests mcp.InputRequestMap) string {
	ids := make([]string, 0, len(requests))
	for id := range requests {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return strings.Join(ids, ", ")
}
