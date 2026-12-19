package platform

import (
	"context"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/mcpobs"
	"github.com/txn2/mcp-data-platform/internal/platform/callcatchup"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/connroute"
	"github.com/txn2/mcp-data-platform/internal/platform/mwchain"
	"github.com/txn2/mcp-data-platform/internal/platform/provenance"
	"github.com/txn2/mcp-data-platform/internal/platform/resultbudget"
	"github.com/txn2/mcp-data-platform/internal/platform/schemagate"
	"github.com/txn2/mcp-data-platform/internal/platform/toolargs"
	"github.com/txn2/mcp-data-platform/internal/platform/toolratelimit"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/toolhelp"
	"github.com/txn2/mcp-data-platform/internal/toolschema"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// mwName identifies a receiving middleware within the canonical chain order.
// Names are stable identifiers used both to declare ordering dependencies and
// to produce named errors when the declared order is invalid.
type mwName = mwchain.Name

const (
	mwMethodObserver      mwName = "method_observer"
	mwReferenceScheme     mwName = "reference_scheme"
	mwResultType          mwName = "result_type"
	mwIcons               mwName = "icons"
	mwDescriptionOverride mwName = "description_override"
	mwPromptVisibility    mwName = "prompt_visibility"
	mwToolVisibility      mwName = "tool_visibility"
	mwSessionHandleSchema mwName = "session_handle_schema"
	mwPurposeSchema       mwName = "purpose_schema"
	mwOutputSchema        mwName = "output_schema"
	mwMCPApps             mwName = "mcp_apps"
	mwToolCall            mwName = "tool_call" // auth/authz; writes PlatformContext via context.WithValue
	mwSessionGate         mwName = "session_gate"
	mwWorkflowGate        mwName = "workflow_gate"
	mwSchemaGate          mwName = "schema_gate"
	mwRateLimit           mwName = "rate_limit"
	mwReflexiveCapture    mwName = "reflexive_capture"
	mwCallArguments       mwName = "call_arguments"
	mwTracing             mwName = "tracing"
	mwMetrics             mwName = "metrics"
	mwAudit               mwName = "audit"
	mwErrorContract       mwName = "error_contract"
	mwHelp                mwName = "help"
	mwArgumentRefusal     mwName = "argument_refusal"
	mwConnectionRoute     mwName = "connection_route"
	mwRepeatRefusal       mwName = "repeat_refusal"
	mwConsent             mwName = "consent"
	mwTasks               mwName = "tasks"
	mwClientLogging       mwName = "client_logging"
	mwManagedResource     mwName = "managed_resource"
	mwCallReference       mwName = "call_reference"
	mwEnrichment          mwName = "enrichment"
	mwResultBudget        mwName = "result_budget"
	mwResultCapture       mwName = "result_capture"
	mwUnwrapJSON          mwName = "unwrap_json"
	mwCallHandlers        mwName = "call_handlers"
	mwReread              mwName = "reread"
)

// mwSpec declares one receiving middleware's identity, the middlewares that
// MUST be outer to it (run earlier on a tools/call request), and how to
// register it on the server. A middleware that reads a value another writes
// via context.WithValue — the canonical case is every PlatformContext reader
// depending on the auth/authz middleware — must never be positioned outer to
// its writer, or the value is invisible downstream.
type mwSpec = mwchain.Spec

// receivingMiddlewareChain declares the canonical receiving-middleware chain in
// execution order: outermost (index 0, runs first on a tools/call request) to
// innermost (runs last, closest to the handler). The declared order and the
// per-middleware Requires list make the ordering a checked invariant rather
// than a comment (issue #758): mwchain.Validate rejects any arrangement in
// which a required (outer) middleware is positioned inner to the middleware
// that depends on it.
//
// Register funcs may skip their AddReceivingMiddleware call when the feature is
// disabled; the declared position is what the invariant protects, independent
// of which middlewares are enabled at runtime.
func (p *Platform) receivingMiddlewareChain() []mwSpec {
	// One reading of the server's advertised schemas serves the argument
	// refusal (#2811) and help (#2815).
	schemas := toolschema.New(p.mcpServer, toolschema.DefaultTTL)
	return []mwSpec{
		// Method observer (outermost): a span and a count for every method other than tools/call (#1889).
		{Name: mwMethodObserver, Register: func() { p.mcpServer.AddReceivingMiddleware(mcpobs.Middleware(p.obs.Tracer(), p.obs.Metrics())) }},

		// Reference scheme: every reference in a request reaches the layers
		// below canonical, and every one in a result leaves under the
		// deployment's scheme (#2776). Outer to everything that writes one.
		{Name: mwReferenceScheme, Register: func() { p.mcpServer.AddReceivingMiddleware(refscheme.Middleware(referenceSchemeOptions())) }},

		// Result type: types every result the layers below hand back, theirs included (#1382, #1383).
		{Name: mwResultType, Register: func() { p.mcpServer.AddReceivingMiddleware(middleware.MCPResultTypeMiddleware()) }},

		// List decorators: shape tools/list, prompts/list, and
		// resources/list responses. They do not touch PlatformContext.
		{Name: mwIcons, Register: p.addIconMiddleware},
		{Name: mwDescriptionOverride, Register: p.addDescriptionOverrideMiddleware},
		{Name: mwPromptVisibility, Register: p.addPromptVisibilityMiddleware},
		{Name: mwToolVisibility, Register: p.addToolVisibilityMiddleware},
		{Name: mwSessionHandleSchema, Register: p.addSessionHandleSchemaMiddleware},
		// Advertises the purpose argument (#1317) on the gated tools' input
		// schemas, from the same resolver the tool-call path enforces with, so
		// the advertised set and the enforced set are one predicate. Owned by
		// the purposegate seam, so the facade gains no field or method for it.
		{Name: mwPurposeSchema, Register: func() {
			if r := toolargs.BuildPurposeResolver(p.config.Purpose, p.toolkitRegistry); r != nil {
				p.mcpServer.AddReceivingMiddleware(middleware.MCPPurposeSchemaMiddleware(r))
			}
		}},
		// Opens every advertised output schema to the keys the chain below adds
		// to structuredContent (#1381).
		{Name: mwOutputSchema, Register: func() { p.mcpServer.AddReceivingMiddleware(middleware.MCPOutputSchemaMiddleware()) }},
		{Name: mwMCPApps, Register: p.addMCPAppsMiddleware},

		// What is kept of a call's arguments (#3183), decided once, outside everything that records the call.
		{Name: mwCallArguments, Register: func() { p.mcpServer.AddReceivingMiddleware(callargs.Middleware(callargs.Among(p.toolkitRegistry))) }},

		// Observers of every tools/call (#1892): OUTER to auth/authz and the
		// gates, so a refused call still yields its span, its
		// mcp_tool_calls_total increment and its audit row. Each attaches the
		// PlatformContext auth then fills in (middleware.ensurePlatformContext)
		// and reads it after the call returns. Tracing is outermost of them so the span
		// covers the whole call and parents every child span below.
		{Name: mwTracing, Requires: []mwName{mwCallArguments}, Register: p.addTracingMiddleware},
		{Name: mwMetrics, Register: p.addMetricsMiddleware},
		{Name: mwAudit, Requires: []mwName{mwCallArguments}, Register: p.addAuditMiddleware},

		// Auth/authz fills in the PlatformContext the observers above
		// attached; it must be outer to every reader below, and inner to the
		// observers so its refusals are observed.
		{Name: mwToolCall, Requires: []mwName{mwTracing, mwMetrics, mwAudit}, Register: p.addToolCallMiddleware},

		// Gates: block tools before they reach the handler and enrichment. Both
		// read PlatformContext, and the workflow gate is inner to the session
		// gate so platform_info takes precedence. A gated call is still
		// observed by the three middlewares above.
		{Name: mwSessionGate, Requires: []mwName{mwToolCall}, Register: p.addSessionGateMiddleware},
		{Name: mwWorkflowGate, Requires: []mwName{mwToolCall, mwSessionGate}, Register: p.addWorkflowGateMiddleware},
		// Schema gate (#2386): after SEARCH_REQUIRED, outer to the error contract it reads.
		{Name: mwSchemaGate, Requires: []mwName{mwToolCall, mwWorkflowGate}, Register: p.addSchemaGateMiddleware},

		// Per-user rate limiter (#929): a safety net that refuses tools/call
		// requests over a generous per-identity limit before they reach the
		// handler or upstream. Inner to the gates so it only meters calls that
		// pass them and would actually execute; outer to enrichment so a
		// refused call does none of that work. Its refusal is observed above
		// like every other (#1892). Reads PlatformContext (identity), so it
		// requires the auth/authz middleware that writes it. The limiter is owned by the
		// toolratelimit seam and its lifetime is tracked on the lifecycle, so
		// registration is an inline closure rather than a *Platform method: the
		// platform facade gains no field or method for this subsystem.
		{Name: mwRateLimit, Requires: []mwName{mwToolCall}, Register: func() {
			if !p.config.RateLimit.IsEnabled() {
				return
			}
			rpm := p.config.RateLimit.EffectiveRPM()
			burst := p.config.RateLimit.EffectiveBurst()
			h := toolratelimit.New(rpm, burst, p.config.RateLimit.ExemptTools, p.obs.Metrics())
			p.mcpServer.AddReceivingMiddleware(h.Middleware())
			// Close the limiter's eviction goroutine on shutdown via the
			// lifecycle, so no Platform field is needed to hold it for teardown.
			p.lifecycle.OnStop(func(context.Context) error {
				h.Close()
				return nil
			})
			slog.Info("tool-call rate limiter enabled",
				"requests_per_minute", rpm,
				"burst", burst,
				"exempt_tools", p.config.RateLimit.ExemptTools,
			)
		}},

		// Reflexive capture reads PlatformContext (identity/session/tool
		// metadata), so it requires the auth/authz middleware that writes it.
		// It observes the tool result on the way out and must see the
		// normalized error the error contract produces, so it is outer to it
		// (encoded on mwErrorContract's Requires below).
		{Name: mwReflexiveCapture, Requires: []mwName{mwToolCall}, Register: p.addReflexiveCaptureMiddleware},

		// Error contract normalizes handler errors; it is inner to audit/metrics
		// and reflexive capture so they observe the normalized {code, category}
		// on the way out rather than the raw handler error.
		// Repeated refusal (#2820): the second identical refusal in a session says how to report what the platform cannot do.
		{Name: mwRepeatRefusal, Requires: []mwName{mwAudit, mwMetrics}, Register: func() {
			p.mcpServer.AddReceivingMiddleware(toolhelp.RepeatMiddleware(func(ctx context.Context) string {
				if pc := middleware.GetPlatformContext(ctx); pc != nil {
					return pc.SessionID
				}
				return ""
			}, p.db))
		}},
		// Argument refusal (#2811): names what the tool accepts, outer to the error contract whose refusal it reads.
		{Name: mwArgumentRefusal, Requires: []mwName{mwAudit, mwMetrics}, Register: func() {
			p.mcpServer.AddReceivingMiddleware(toolhelp.RefusalMiddleware(schemas.InputSchema))
		}},
		// Connection routing (#2812): a connection sent to a tool of another kind is named with its kind's tools.
		{Name: mwConnectionRoute, Requires: []mwName{mwAudit, mwMetrics}, Register: func() {
			p.mcpServer.AddReceivingMiddleware(connroute.Middleware(p.connectionRoutes()))
		}},
		{Name: mwErrorContract, Requires: []mwName{mwAudit, mwMetrics, mwReflexiveCapture, mwRepeatRefusal, mwArgumentRefusal, mwConnectionRoute}, Register: p.addErrorContractMiddleware},

		// Help (#2815): every multi-command tool answers help from its schema, inside authorization and the gates.
		{Name: mwHelp, Requires: []mwName{mwToolCall, mwWorkflowGate, mwRateLimit, mwErrorContract}, Register: func() {
			p.mcpServer.AddReceivingMiddleware(toolhelp.HelpMiddleware(schemas.InputSchema))
		}},

		// Consent (#2052): toolkits' prompts (Trino's cost and PII), inside authorization and the gates, inside the error contract.
		{Name: mwConsent, Requires: []mwName{mwToolCall, mwWorkflowGate, mwRateLimit, mwErrorContract}, Register: func() { p.toolkitRegistry.InstallConsentLayers(p.mcpServer) }},

		// Tasks (#2009): inside authorization, the gates, consent and audit; the result layers run with the work.
		{Name: mwTasks, Requires: []mwName{mwToolCall, mwWorkflowGate, mwRateLimit, mwErrorContract, mwConsent, mwAudit}, Register: p.addTasks},

		// Result budget (#1878): reads PlatformContext; outer to the call
		// reference and enrichment so it measures what the client receives.
		{Name: mwResultBudget, Requires: []mwName{mwToolCall}, Register: func() {
			p.mcpServer.AddReceivingMiddleware(resultbudget.Middleware(p.config.Tools.ResultBudget, resultbudget.RegistryLookup(p.toolkitRegistry)))
		}},

		{Name: mwClientLogging, Register: p.addClientLoggingMiddleware},
		{Name: mwManagedResource, Register: p.addManagedResourceMiddleware},

		// The call reference stamps a data call's own audit event id onto its
		// result. It reads PlatformContext (pc.EventID, pc.ToolkitKind), so it
		// requires the auth/authz middleware that writes them.
		// Only when audit records: without a stored call there is nothing to refer to (#1320).
		{Name: mwCallReference, Requires: []mwName{mwToolCall}, Register: func() {
			if p.audit.Recording() {
				// A call the catalog declines gets no reference to cite: the
				// id would resolve to nothing (#1614, #1624).
				excluded := callrecord.NewExclusion(p.config.Calls.ExcludePersonas).WithServiceAccounts(p.personaRegistry)
				p.mcpServer.AddReceivingMiddleware(
					middleware.MCPCallReferenceMiddleware(provenance.SourceToolkitKinds(), excluded.Excludes))
			}
		}},

		// Enrichment reads PlatformContext and sets EnrichmentApplied and EnrichmentBytes on the way out;
		// audit, tracing, client logging and metrics read them after next() returns, so they are outer to it.
		{Name: mwEnrichment, Requires: []mwName{mwToolCall, mwTracing, mwMetrics, mwAudit, mwClientLogging}, Register: p.addEnrichmentMiddleware},

		// Result capture (#1878): the tool's own result, for the budget.
		{Name: mwResultCapture, Requires: []mwName{mwResultBudget}, Register: func() {
			p.mcpServer.AddReceivingMiddleware(resultbudget.Capture())
		}},

		// Tool-call handlers (#2436): inside authorization, the gates, consent and tasks; inner to the result layers.
		{Name: mwCallHandlers, Requires: []mwName{mwToolCall, mwWorkflowGate, mwSchemaGate, mwRateLimit, mwErrorContract, mwConsent, mwTasks, mwAudit, mwResultBudget, mwCallReference, mwEnrichment, mwResultCapture}, Register: func() {
			p.mcpServer.AddReceivingMiddleware(callrun.RuntimeMiddleware(func() *callrun.Runtime { return p.scripts.CallHandlers() })) // read per call: WireRuntime binds p.scripts later
		}},

		// Unwrap JSON: rewrites tool arguments before the handler runs.
		{Name: mwUnwrapJSON, Register: p.addUnwrapJSONMiddleware},
		// Reread (innermost, #3037): a trino_query that lost a partition while it was planned runs again, as one call.
		{Name: mwReread, Requires: []mwName{mwToolCall, mwRateLimit, mwAudit, mwCallHandlers}, Register: func() { p.mcpServer.AddReceivingMiddleware(trinokit.RereadMiddleware()) }},
	}
}

// --- Receiving-middleware registration helpers ---
//
// Each helper performs the AddReceivingMiddleware call for one entry in the
// canonical chain, applying that middleware's enablement condition. They are
// invoked by finalizeSetup in innermost-first order so the declared
// outermost-first chain is realized on the server.

// addUnwrapJSONMiddleware injects unwrap_json=true into trino_query and
// trino_execute arguments so single-row VARCHAR-of-JSON results are returned as
// parsed objects. Innermost so the modified arguments reach the handler.
func (p *Platform) addUnwrapJSONMiddleware() {
	if p.config.Enrichment.IsUnwrapJSONEnabled() {
		p.mcpServer.AddReceivingMiddleware(middleware.MCPUnwrapJSONMiddleware())
	}
}

// addClientLoggingMiddleware sends enrichment info to the client via session.Log().
func (p *Platform) addClientLoggingMiddleware() {
	if p.config.ClientLogging.IsEnabled() {
		p.mcpServer.AddReceivingMiddleware(
			middleware.MCPClientLoggingMiddleware(middleware.ClientLoggingConfig{
				Enabled: true,
			}),
		)
	}
}

// addErrorContractMiddleware normalizes every tools/call error result into a
// self-describing {code, category, message, hint} envelope and recovers a
// panicking handler into a categorized internal error (#539). Registered inner
// to Audit/Metrics so they observe the normalized category, and outer to the
// handler whose results it normalizes. Always on: an uncategorized error result
// must never reach the agent as an opaque string.
func (p *Platform) addErrorContractMiddleware() {
	p.mcpServer.AddReceivingMiddleware(
		middleware.MCPErrorContractMiddleware(),
	)
}

// addAuditMiddleware logs tool calls. Outer to MCPToolCallMiddleware so a
// refused call is audited (#1892); it attaches the PlatformContext that
// middleware fills in.
func (p *Platform) addAuditMiddleware() {
	if p.config.Audit.IsToolCallLoggingEnabled() {
		p.mcpServer.AddReceivingMiddleware(
			middleware.MCPAuditMiddleware(
				p.audit.Logger(),
				middleware.WithParameterLogging(p.config.Audit.IsParameterLoggingEnabled()),
				middleware.WithRedactKeys(p.config.Audit.RedactKeys),
			),
		)
	}
}

// addMetricsMiddleware records tool_calls_total / tool_call_duration_seconds
// and the in-flight gauge. Outer to MCPToolCallMiddleware so a refused call is
// counted (#1892); it reads the tool, toolkit_kind and persona that middleware
// fills in after the call returns. Safe to register unconditionally: the
// middleware short-circuits on a nil-or-disabled recorder.
func (p *Platform) addMetricsMiddleware() {
	if p.obs.Metrics().Enabled() {
		p.mcpServer.AddReceivingMiddleware(
			middleware.MCPMetricsMiddleware(p.obs.Metrics()),
		)
	}
}

// addTracingMiddleware opens the per-tool-call OTel span that becomes the
// parent of every downstream adapter span via context propagation. Like Metrics
// it sits outer to MCPToolCallMiddleware, so a refused call has its span
// (#1892), and outer to the handler. Safe to register unconditionally: the
// middleware short-circuits on a nil/disabled tracer.
func (p *Platform) addTracingMiddleware() {
	if p.obs.Tracer().Enabled() {
		p.mcpServer.AddReceivingMiddleware(
			middleware.MCPTracingMiddleware(p.obs.Tracer()),
		)
	}
}

// addWorkflowGateMiddleware refuses query tools until search has been called in
// the session (issue #787). It short-circuits a blocked call with a
// SEARCH_REQUIRED error result and never runs the handler. Inner to the session
// gate so platform_info takes precedence, and outer to enrichment so a blocked
// call is not enriched; the observers outer to it record the refusal (#1892).
func (p *Platform) addWorkflowGateMiddleware() {
	if p.workflowTracker != nil {
		p.mcpServer.AddReceivingMiddleware(
			middleware.MCPWorkflowGateMiddleware(p.workflowTracker),
		)
	}
}

// addSchemaGateMiddleware installs the schema gate on the SQL tools (#2386, #2387).
func (p *Platform) addSchemaGateMiddleware() {
	mw, stop := schemagate.Wire(p.db, p.config.Sessions.Handles.DiscoveryTTL(p.config.Server.Streamable.SessionTimeout), p.toolkitRegistry, p.semanticProvider, p.config.Workflow.IsRequireSchemaEnabled())
	p.lifecycle.OnStop(func(context.Context) error { stop(); return nil })
	p.mcpServer.AddReceivingMiddleware(mw)
}

// addSessionGateMiddleware blocks non-exempt tools until platform_info is
// called. Inner to Auth/Authz so PlatformContext is available; a gated call
// is recorded by the observers outer to both (#1892).
func (p *Platform) addSessionGateMiddleware() {
	if p.sessionGate != nil {
		p.mcpServer.AddReceivingMiddleware(
			middleware.MCPSessionGateMiddleware(p.sessionGate),
		)
	}
}

// addToolCallMiddleware authenticates and authorizes users and fills in the
// PlatformContext the observers attached (creating it when registered alone).
// Must be outer to every PlatformContext reader below it so the value is
// available in the ctx they receive, and inner to tracing, metrics and audit
// so a refusal reaches them as the call's result (#1892). The
// session-handle resolver (#792) runs inside it, adopting the explicit handle
// onto pc.SessionID before the gates and audit observe it, followed by the
// purpose resolver (#1317), which takes the stated purpose off the request onto
// pc.Purpose for the same observers.
func (p *Platform) addToolCallMiddleware() {
	p.mcpServer.AddReceivingMiddleware(
		middleware.MCPToolCallMiddleware(p.authenticator, p.authorizer, p.toolkitRegistry, middleware.ToolCallConfig{
			Transport:       p.config.Server.Transport,
			AdminPersona:    p.config.Admin.Persona,
			WorkflowTracker: p.workflowTracker,
			SessionResolver: p.buildSessionResolver(),
			PurposeResolver: toolargs.BuildPurposeResolver(p.config.Purpose, p.toolkitRegistry),
			ConnectionCatchUp: callcatchup.New(p.toolkitRegistry, callcatchup.Reader(
				p.connectionStore, ErrConnectionNotFound,
				func(inst *ConnectionInstance) map[string]any { return inst.Config })),
			ToolRegistered: p.isPlatformTool,
		}),
	)
}

// isPlatformTool reports whether name is one of the platform's own tools,
// which the toolkit registry does not know. Consulted only for a name the
// registry misses, so a caller's invented name costs the small list once.
func (p *Platform) isPlatformTool(name string) bool {
	for _, t := range p.PlatformTools() {
		if t.Name == name {
			return true
		}
	}
	return false
}
