package observability

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	prombridge "go.opentelemetry.io/contrib/bridges/prometheus"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/txn2/mcp-data-platform/internal/buildinfo"
)

// Instrument names follow the OpenTelemetry convention of NOT
// including the Prometheus "_total" suffix on counters or the
// "_seconds" suffix on histograms with a time unit — the Prometheus
// exporter appends those automatically based on instrument type and
// unit. The dashboard JSON and the docs reference the EXPOSED names
// (with suffixes) since that is what scrapers and PromQL queries
// observe.
//
// Exposed names:
//   - mcp_tool_calls_total{tool, toolkit_kind, persona, status_category, source}
//   - mcp_tool_call_duration_seconds{tool, toolkit_kind, persona, status_category}
//   - mcp_inflight_tool_calls
//   - mcp_enrichment_bytes_total{tool, toolkit_kind, persona}
//   - apigateway_outbound_total{connection, http_status_class, status_category, persona}
//   - apigateway_outbound_duration_seconds{connection, http_status_class, status_category}
//   - apigateway_inbound_requests_total{connection, operation_id, method, status_class, identity}
//   - apigateway_inbound_duration_seconds{connection, operation_id, method, status_class}
//
// Tool-call cardinality: tool is the registered tool set, with one value
// (ToolLabelUnregistered) for every name a caller sent that no toolkit
// registers, so a caller cannot mint a series per invented name (#1892).
// source is the closed set of ways a call arrives (mcp, admin, rest, script)
// and is on the call counter only, so the histogram's bucket series do not
// multiply by it.
//
// Outbound cardinality: connection is operator-configured (small);
// http_status_class and status_category are closed sets; persona is the
// operator-defined persona the call was authorized under, which is what
// separates an automated principal's traffic from an analyst's on a
// connection they share (#1615). Persona is recorded ONLY on the call
// counter, never on the duration histogram, for the reason identity is
// kept off the inbound histogram: bucket series would multiply by the
// principal dimension.
//
// Inbound cardinality: the inbound series count is bounded by
// connections × operation_ids × methods × status_classes × identities.
// connection is operator-configured (small); method and status_class are
// closed sets (~7 and 5); operation_id is bounded by the catalog's
// operation count and falls back to "unknown" for connections with no
// catalog or requests that match no spec path; identity is the API key
// name for key auth, "oidc" for a signed-in person and "unknown" when
// unauthenticated: it is bounded by the operator's key list, never by the
// number of people, and never carries an address (#1892). identity is
// recorded ONLY on the request counter, never on the duration histogram,
// to keep the histogram's bucket series from multiplying by the identity
// dimension.
const (
	instToolCalls         = "mcp_tool_calls"
	instToolCallDuration  = "mcp_tool_call_duration"
	instInflightToolCalls = "mcp_inflight_tool_calls"
	instSessionResolution = "mcp_session_resolution"
	// Unit-less instrument name; the Prometheus exporter appends the "By"
	// unit as "_bytes" (and "_total" for the counter), yielding
	// mcp_enrichment_bytes_total — mirroring how mcp_tool_call_duration +
	// unit "s" exports as mcp_tool_call_duration_seconds. Keeps the name from
	// baking in the unit suffix twice.
	instEnrichmentBytes      = "mcp_enrichment"
	instAPIGwOutbound        = "apigateway_outbound"
	instAPIGwOutboundLatency = "apigateway_outbound_duration"
	instAPIGwInbound         = "apigateway_inbound_requests"
	instAPIGwInboundLatency  = "apigateway_inbound_duration"

	// instAuditEventsDropped counts audit events lost by the bounded async
	// writer — queue-full drops plus writes that failed or were abandoned
	// at the per-write timeout (issue #884). Exposed name:
	// audit_events_dropped_total. A non-zero, growing value means the audit
	// store is stalled, out of reach or refusing events, and rows are being lost
	// (async audit delivery is best-effort).
	instAuditEventsDropped = "audit_events_dropped"

	// instRateLimited counts authenticated tools/call requests refused by the
	// per-user rate limiter (issue #929). Exposed name: mcp_rate_limited_total.
	// A non-zero, growing value means a principal is hitting the tool-call
	// backstop — a runaway agent loop or a misbehaving/compromised account —
	// and its excess calls are being shed before they reach the handler, audit
	// pipeline, or upstream. Carries no labels: the throttled identity and tool
	// live in the refusal's slog line, not in a high-cardinality metric.
	instRateLimited = "mcp_rate_limited"

	// instRateLimitQueued counts tools/call requests from a script principal
	// that the per-user rate limiter held until a token was available instead
	// of refusing (issue #1534). Exposed name: mcp_rate_limit_queued_total. A
	// growing value means a deployment's scheduled scripts are running against
	// the sustained rate: the runs still complete, and the time they spend
	// waiting is what raising rate_limit.requests_per_minute would recover.
	// Carries no labels, for the same reason instRateLimited does not.
	instRateLimitQueued = "mcp_rate_limit_queued"

	// Toolkit and provider instruments (issue #461). Exposed names add the
	// "_total" / "_seconds" suffixes the Prometheus exporter appends:
	//   - trino_queries_total{status, query_kind}
	//   - trino_query_duration_seconds{query_kind}
	//   - s3_operations_total{operation, status}
	//   - s3_operation_duration_seconds{operation}
	//   - oauth_token_issuance_total{grant_type, status}
	//   - oauth_token_refresh_total{status}
	//   - oauth_token_refresh_duration_seconds
	//
	// NOTE: trino_bytes_scanned_total from the original acceptance criteria is
	// NOT implemented: mcp-trino v1.3.0 QueryStats exposes row_count, duration,
	// truncated, limit_applied, and query_id but no bytes-scanned figure, so
	// there is no honest source for it. Revisit if the upstream client adds it.
	// Managed-script execution (#1307). Nothing about a script run was
	// measured before: the run rows carry the history, but an operator watching
	// the platform could not see that the automations were failing, slowing
	// down, or piling up without querying the database.
	instScriptRuns        = "script_runs"
	instScriptRunDuration = "script_run_duration"
	instScriptRunsRunning = "script_runs_running"
	instScriptMissedFires = "script_missed_fires"
	// The run worker's admission (#1843): what kept a replica from claiming
	// another run, and how long a run waited in the queue once it was due, so
	// an operator can tell capacity from load as what holds work back.
	instScriptAdmissionRefusals = "script_run_admission_refusals"
	instScriptQueueWait         = "script_run_queue_wait"
	instScriptRunReclaims       = "script_run_reclaims"

	instTrinoQueries        = "trino_queries"
	instTrinoQueryDuration  = "trino_query_duration"
	instS3Operations        = "s3_operations"
	instS3OpDuration        = "s3_operation_duration"
	instOAuthIssuance       = "oauth_token_issuance"
	instOAuthRefresh        = "oauth_token_refresh"
	instOAuthRefreshLatency = "oauth_token_refresh_duration"

	// DB connection-pool instruments (issue #461), observed at scrape time
	// from (*sql.DB).Stats() via a single registered callback. Exposed names:
	//   - db_pool_open_connections{pool}
	//   - db_pool_in_use{pool}
	//   - db_pool_idle{pool}
	//   - db_pool_wait_count_total{pool}
	//   - db_pool_wait_duration_seconds_total{pool}
	instDBPoolOpen         = "db_pool_open_connections"
	instDBPoolInUse        = "db_pool_in_use"
	instDBPoolIdle         = "db_pool_idle"
	instDBPoolWaitCount    = "db_pool_wait_count"
	instDBPoolWaitDuration = "db_pool_wait_duration"
	instDBPoolMaxOpen      = "db_pool_max_open_connections"
)

// unitSeconds is the OTel unit for duration histograms; the Prometheus exporter
// turns it into the "_seconds" name suffix.
const unitSeconds = "s"

// unitBytes is the OTel unit for byte-count instruments; the Prometheus exporter
// turns it into the "_bytes" name suffix.
const unitBytes = "By"

// UpstreamStatus maps an error from an external dependency (Trino, S3,
// an IdP) to a bounded status label: nil is StatusOK, anything else is
// StatusUpstreamErr. It reuses the platform's existing status taxonomy
// (see status.go) rather than introducing a parallel client_err/server_err set.
// Call sites with an HTTP status code should use HTTPStatusCategory instead.
func UpstreamStatus(err error) string {
	if err == nil {
		return StatusOK
	}
	return StatusUpstreamErr
}

// Histogram bucket boundaries (seconds). Tuned for tool-call and
// outbound-HTTP latencies the platform actually serves: most calls
// finish in tens to hundreds of milliseconds; the upper buckets cover
// the long-tail (large Trino queries, slow upstream
// APIs) without wasting series on sub-millisecond buckets.
//
// OTel histogram bounds are config, not state.
var defaultDurationBuckets = []float64{
	0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60,
}

// webhookAckBuckets are webhook_ack_seconds' bounds: the platform's, with
// edges at 1.5, 2 and 3 seconds around the timeouts senders give up at, so a
// crossing of a 2 second give-up is visible (#2651).
//
// OTel histogram bounds are config, not state.
var webhookAckBuckets = []float64{
	0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 1.5, 2, 2.5, 3, 5, 10, 30, 60,
}

// Attribute keys. Constants so a typo can't silently create a new
// label dimension at runtime.
const (
	attrTool           = "tool"
	attrToolkitKind    = "toolkit_kind"
	attrPersona        = "persona"
	attrStatusCategory = "status_category"
	attrConnection     = "connection"
	attrSource         = "source"
	attrHTTPStatus     = "http_status_class"
	attrOperationID    = "operation_id"
	attrMethod         = "method"
	attrStatusClass    = "status_class"
	attrIdentity       = "identity"
	// Toolkit / provider metric attribute keys (issue #461).
	attrScript    = "script"
	attrReason    = "reason"
	attrTrigger   = "trigger"
	attrStatus    = "status"
	attrQueryKind = "query_kind"
	attrOperation = "operation"
	attrGrantType = "grant_type"
	attrPool      = "pool"
)

// MetricLabelUnknown is the single value every principal label falls back
// to when no principal could be resolved. Recording one fixed value keeps
// an unauthenticated or pre-authorization call countable without minting a
// series per unresolved caller.
const MetricLabelUnknown = "unknown"

// ToolLabelUnregistered is the tool label for a tools/call naming a tool no
// toolkit registers. The name a caller sends is theirs to choose, and a
// persona allowing "*" admits it as far as the handler lookup, so recording
// it as sent would let one caller mint a series per invented name (#1892).
// The name itself is on the audit row.
const ToolLabelUnregistered = "unregistered"

// PersonaLabel bounds a resolved persona name into a label value. An empty
// name -- a call that failed authentication, or one assembled outside the
// tool-call middleware -- becomes MetricLabelUnknown, so mcp_tool_calls_total
// and apigateway_outbound_total name an unresolved principal identically
// (#1615). Applied inside the Record methods rather than at each call site,
// so the bound holds for every recorder.
func PersonaLabel(persona string) string {
	if persona == "" {
		return MetricLabelUnknown
	}
	return persona
}

// ToolCallAttrs is the bounded label set for tool-call metrics. The
// metrics layer never reads request bodies, user identifiers, or
// session IDs — those are span attributes (phase 2) and audit log
// fields, not Prometheus labels. Persona is bounded by the deployment's
// persona definitions and records MetricLabelUnknown when the call never
// reached persona resolution, which is the same value the api-gateway's
// outbound counter records for the same case (#1615). Source is how the
// call arrived (the audit event's source: mcp, admin, rest, script), so
// an agent's traffic, a portal replay, the REST shim and a managed
// script's run are separable; it is on the call counter only.
type ToolCallAttrs struct {
	Tool           string
	ToolkitKind    string
	Persona        string
	StatusCategory string
	Source         string
}

// APIGatewayAttrs is the bounded label set for outbound HTTP from the
// apigateway toolkit. Connection is operator-configured (small set);
// the URL, path, query string, and raw status code are NOT recorded
// as labels — they would be cardinality bombs and live on trace
// spans instead.
//
// Persona is the persona the call was authorized under, the dimension
// that separates an automated principal's traffic from an analyst's on
// a connection they share (#1615). It is bounded by the deployment's
// persona definitions, which an operator authors; the caller's identity
// -- an OIDC subject, one per person -- is deliberately NOT a label
// here, since it grows with the organization. An unresolved persona
// records MetricLabelUnknown, one fixed value rather than a new series.
// Persona is applied to the call counter only; RecordAPIGatewayOutbound
// states why.
type APIGatewayAttrs struct {
	Connection      string
	HTTPStatusClass string
	StatusCategory  string
	Persona         string
	// OperationID and Method name the operation of the API catalog, and
	// Identity the API key the call was made with, "script" for a script and
	// "oidc" for people. OperationID is unknown for a request the catalog has
	// no operation for, so a path never becomes a label (#3436).
	OperationID string
	Method      string
	Identity    string
}

// APIGatewayInboundAttrs is the bounded label set for inbound HTTP
// requests to the apigateway REST shim. OperationID is the OpenAPI
// operationId resolved from the connection's catalog ("unknown" when
// unresolved); Identity is the API key name, "oidc" for a signed-in
// person, or "unknown" when unauthenticated. The raw path, query string, and numeric status
// code are NOT labels; they are cardinality bombs and belong on trace
// spans. Identity is applied to the request counter only (see
// RecordAPIGatewayInbound).
type APIGatewayInboundAttrs struct {
	Connection  string
	OperationID string
	Method      string
	StatusClass string
	Identity    string
}

// Metrics owns the OTel MeterProvider and the registered
// instruments. A nil *Metrics is a valid no-op recorder: every Record
// method becomes a fast nil-check, so call sites can record
// unconditionally without an enabled check.
type Metrics struct {
	cfg      Config
	provider *sdkmetric.MeterProvider
	registry *prometheus.Registry
	handler  http.Handler

	toolCallsTotal        metric.Int64Counter
	toolCallDuration      metric.Float64Histogram
	inflightToolCalls     metric.Int64UpDownCounter
	sessionResolutions    metric.Int64Counter
	enrichmentBytesTotal  metric.Int64Counter
	apigwOutboundTotal    metric.Int64Counter
	apigwOutboundDuration metric.Float64Histogram
	apigwInboundTotal     metric.Int64Counter
	apigwInboundDuration  metric.Float64Histogram
	auditEventsDropped    metric.Int64Counter
	rateLimited           metric.Int64Counter
	rateLimitQueued       metric.Int64Counter

	// Toolkit / provider instruments (issue #461).
	scriptRunsTotal   metric.Int64Counter
	scriptRunDuration metric.Float64Histogram
	scriptRunsRunning metric.Int64UpDownCounter
	scriptMissedFires metric.Int64Counter
	scriptRefusals    metric.Int64Counter
	scriptReclaims    metric.Int64Counter
	scriptQueueWait   metric.Float64Histogram

	trinoQueriesTotal    metric.Int64Counter
	trinoQueryDuration   metric.Float64Histogram
	s3OperationsTotal    metric.Int64Counter
	s3OpDuration         metric.Float64Histogram
	oauthIssuanceTotal   metric.Int64Counter
	oauthRefreshTotal    metric.Int64Counter
	oauthRefreshDuration metric.Float64Histogram

	// Background embedding queue instruments (#1837), metrics_indexjobs.go.
	index indexJobInstruments

	// Inbound webhook instruments (#1870), metrics_webhooks.go.
	webhook webhookInstruments
	// webhookTelemetry is the webhooks page's history as series (#2150).
	webhookTelemetry webhookTelemetryInstruments
	// callHandlersLayer is the tool-call handlers' own time per call (#2653).
	callHandlersLayer metric.Float64Histogram

	// Inbound HTTP and MCP method instruments (#1889), metrics_http.go.
	http httpInstruments

	// Outbound HTTP, egress, retry, embedding and MCP gateway instruments
	// (#1895), metrics_outbound.go.
	outbound outboundInstruments

	// Authentication, configuration, platform-state and domain-operation
	// instruments (#1898), metrics_domain.go and metrics_ops.go.
	domain   domainInstruments
	capacity capacityInstruments
	// Application database health gauges (#2409), metrics_appdbhealth.go.
	appdbHealth appdbHealthInstruments
	// Background loop, queue and worker instruments (#1897),
	// metrics_background.go.
	bg backgroundInstruments
	// Platform-owned object storage and PostgreSQL statement instruments
	// (#1896), metrics_deps.go.
	deps depInstruments
	// Statements sent to a postgres connection kind's database (#2400),
	// metrics_postgres.go.
	pg postgresInstruments
	// Application database pools, statement cache and transactions (#2402),
	// metrics_postgres.go.
	appdb appdbInstruments

	// DB connection-pool instruments, observed at scrape time from each
	// registered pool's (*sql.DB).Stats(). The six instruments and the
	// callback are registered exactly once at New(); RegisterDBPool only
	// appends to dbPools, which the callback iterates under dbMu.
	meter         metric.Meter
	dbPoolOpen    metric.Int64ObservableGauge
	dbPoolInUse   metric.Int64ObservableGauge
	dbPoolIdle    metric.Int64ObservableGauge
	dbPoolWaitCnt metric.Int64ObservableCounter
	dbPoolWaitDur metric.Float64ObservableCounter
	dbPoolMaxOpen metric.Int64ObservableGauge
	dbMu          sync.RWMutex
	dbPools       []registeredPool

	// shutdownFn calls into the underlying provider. Indirected so
	// tests can simulate a provider that returns an error on Shutdown
	// without needing the SDK to misbehave.
	shutdownFn   func(context.Context) error
	shutdownOnce sync.Once
	shutdownErr  error
}

// New builds a Metrics instance from the supplied config. When
// cfg.Enabled is false New returns (nil, nil) so callers receive a
// no-op recorder without an error path; this keeps the boot sequence
// simple in cmd/mcp-data-platform when metrics are off. The
// nil-no-op shape is intentional and documented on every Record
// method — callers can invoke them unconditionally.
//
// When enabled, New constructs a fresh prometheus.Registry (NOT the
// default registerer) so the platform's metrics are isolated from any
// other library that may publish to the default registry. The Go
// runtime and process collectors are registered explicitly so
// "go_goroutines", "process_cpu_seconds_total", and friends are
// available on the same /metrics endpoint without extra wiring.
func New(cfg Config) (*Metrics, error) {
	if !cfg.Enabled {
		//nolint:nilnil // intentional disabled-no-op return; see Record* methods.
		return nil, nil
	}

	m := &Metrics{cfg: cfg}
	readers, err := m.readers(cfg)
	if err != nil {
		return nil, err
	}

	// The one resource every signal carries (#1893). On the Prometheus side
	// it is exposed as target_info, so a scrape and an OTLP push identify
	// the process the same way.
	opts := []sdkmetric.Option{
		sdkmetric.WithView(durationHistogramView()),
		sdkmetric.WithResource(Resource()),
	}
	for _, r := range readers {
		opts = append(opts, sdkmetric.WithReader(r))
	}
	provider := sdkmetric.NewMeterProvider(opts...)
	meter := provider.Meter(InstrumentationScope)
	m.provider, m.meter, m.shutdownFn = provider, meter, provider.Shutdown

	if err := m.registerInstruments(meter); err != nil {
		_ = provider.Shutdown(context.Background())
		return nil, err
	}
	if err := recordBuildInfo(meter); err != nil {
		_ = provider.Shutdown(context.Background())
		return nil, err
	}
	return m, nil
}

// readers builds the readers cfg.Exporter asks for: the Prometheus exporter
// (which also sets the registry and the /metrics handler) and the periodic
// OTLP push. The periodic reader takes its interval from
// OTEL_METRIC_EXPORT_INTERVAL as the SDK defines it; the OTLP exporter
// connects lazily, so an unreachable collector never delays startup.
func (m *Metrics) readers(cfg Config) ([]sdkmetric.Reader, error) {
	var readers []sdkmetric.Reader
	if cfg.Exporter.Prometheus() {
		reg := prometheus.NewRegistry()
		reg.MustRegister(collectors.NewGoCollector())
		reg.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
		exporter, err := otelprom.New(
			otelprom.WithRegisterer(reg),
			// otel_scope_info says nothing a reader of this endpoint needs
			// and inflates the scrape; target_info stays (#1893).
			otelprom.WithoutScopeInfo(),
		)
		if err != nil {
			return nil, fmt.Errorf("observability: prometheus exporter: %w", err)
		}
		m.registry = reg
		// The instruments first: untimed must be read after them (untimedKinds).
		m.handler = promhttp.HandlerFor(prometheus.Gatherers{reg, m.index.untimedKinds()}, promhttp.HandlerOpts{
			ErrorHandling: promhttp.HTTPErrorOnError,
			// EnableOpenMetrics off — the counter "_total"
			// suffix flag above and most Grafana queries
			// assume classic Prometheus format.
		})
		readers = append(readers, exporter)
	}
	if cfg.Exporter.OTLP() {
		exporter, err := otlpmetricgrpc.New(context.Background(),
			otlpOptions(cfg.OTLP, otlpmetricgrpc.WithEndpoint, otlpmetricgrpc.WithEndpointURL, otlpmetricgrpc.WithInsecure)...)
		if err != nil {
			return nil, fmt.Errorf("observability: otlp metric exporter: %w", err)
		}
		readers = append(readers, sdkmetric.NewPeriodicReader(exporter,
			sdkmetric.WithProducer(runtimeProducer())))
	}
	return readers, nil
}

// runtimeProducer is the Go runtime and process series (go_goroutines,
// go_memstats_*, go_gc_duration_seconds, process_cpu_seconds_total,
// process_open_fds, ...) for the OTLP push, under the names the Prometheus
// listener serves them by, so one dashboard reads either path (#1901). It
// gathers a registry of its own: the Prometheus exporter's registry also holds
// every platform instrument, which the push already carries.
func runtimeProducer() sdkmetric.Producer {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector())
	reg.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return prombridge.NewMetricProducer(prombridge.WithGatherer(reg))
}

// Build-info labels (#1893): the three values a fleet compares to find
// version drift. Each is one value per binary, bounded by the builds a
// deployment runs.
const (
	instBuildInfo  = "mcp_platform_build_info"
	attrVersion    = "version"
	attrCommit     = "commit"
	attrGoVersion  = "go_version"
	buildInfoValue = 1
)

// recordBuildInfo sets mcp_platform_build_info{version,commit,go_version} 1,
// the conventional constant gauge a dashboard joins on to see which build
// each replica runs.
func recordBuildInfo(meter metric.Meter) error {
	g, err := meter.Int64Gauge(instBuildInfo,
		metric.WithDescription("The running build, as 1 under its version, commit and Go version."))
	if err != nil {
		return wrapReg(instBuildInfo, err)
	}
	g.Record(context.Background(), buildInfoValue, metric.WithAttributes(
		attribute.String(attrVersion, buildinfo.Version),
		attribute.String(attrCommit, buildinfo.Commit),
		attribute.String(attrGoVersion, runtime.Version()),
	))
	return nil
}

// durationHistogramView applies the platform's bucket boundaries to
// every histogram so apigateway and tool-call histograms share one
// resolution without per-instrument option duplication. The index-job
// histograms take their own, longer set (indexJobDurationBuckets): one
// view decides both, because two views matching one instrument would
// export it twice.
func durationHistogramView() sdkmetric.View {
	return func(inst sdkmetric.Instrument) (sdkmetric.Stream, bool) {
		if inst.Kind != sdkmetric.InstrumentKindHistogram {
			return sdkmetric.Stream{}, false
		}
		bounds := defaultDurationBuckets
		if isIndexJobHistogram(inst.Name) {
			bounds = indexJobDurationBuckets
		}
		switch inst.Name {
		case instDBClientOperationDuration:
			bounds = dbStatementDurationBuckets
		case instWebhookAck:
			bounds = webhookAckBuckets
		case instCallHandlersLayer:
			bounds = callHandlersLayerBuckets
		}
		return sdkmetric.Stream{
			Name:        inst.Name,
			Description: inst.Description,
			Unit:        inst.Unit,
			Aggregation: sdkmetric.AggregationExplicitBucketHistogram{Boundaries: bounds},
			// Nil (keep every attribute) except for the driver's statement
			// histogram, which keeps only the operation (metrics_deps.go).
			AttributeFilter: histogramAttributeFilter(inst.Name),
		}, true
	}
}

// instErrFmt is the wrapping format used for every instrument
// registration failure so callers can grep on a single prefix.
const instErrFmt = "observability: %s: %w"

// wrapReg wraps an instrument-registration error with its name (or returns nil).
// Centralizing the wrap lets the registration closures return a single
// same-package value instead of a raw meter error, so there is one wrapped
// error path rather than one per instrument.
func wrapReg(name string, err error) error {
	if err != nil {
		return fmt.Errorf(instErrFmt, name, err)
	}
	return nil
}

func (m *Metrics) registerInstruments(meter metric.Meter) error {
	var err error
	m.toolCallsTotal, err = meter.Int64Counter(
		instToolCalls,
		metric.WithDescription("Total number of MCP tool calls the platform answered, refused calls included, labeled by tool, toolkit_kind, persona, status_category and source."),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instToolCalls, err)
	}
	m.toolCallDuration, err = meter.Float64Histogram(
		instToolCallDuration,
		metric.WithDescription("End-to-end MCP tool call latency in seconds, measured at the tool-call middleware."),
		metric.WithUnit(unitSeconds),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instToolCallDuration, err)
	}
	m.inflightToolCalls, err = meter.Int64UpDownCounter(
		instInflightToolCalls,
		metric.WithDescription("Number of MCP tool calls currently in flight at the tool-call middleware."),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instInflightToolCalls, err)
	}
	m.sessionResolutions, err = meter.Int64Counter(
		instSessionResolution,
		metric.WithDescription("Total MCP tool calls by how their session was resolved (explicit handle, transport session, stdio sentinel, or none), for watching migration to explicit session handles (#792)."),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instSessionResolution, err)
	}
	m.enrichmentBytesTotal, err = meter.Int64Counter(
		instEnrichmentBytes,
		metric.WithDescription("Total bytes of cross-enrichment content (semantic context, memories, knowledge pages, discovery notes) appended to tool responses, labeled by tool, toolkit_kind, and persona. Divide by mcp_tool_calls_total for average per-call overhead (#761)."),
		metric.WithUnit(unitBytes),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instEnrichmentBytes, err)
	}
	m.apigwOutboundTotal, err = meter.Int64Counter(
		instAPIGwOutbound,
		metric.WithDescription("Total number of outbound HTTP calls made by the apigateway toolkit, labeled by connection, http_status_class, status_category, the persona the call was authorized under (#1615), operation_id, method and identity."),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instAPIGwOutbound, err)
	}
	m.apigwOutboundDuration, err = meter.Float64Histogram(
		instAPIGwOutboundLatency,
		metric.WithDescription("Outbound HTTP call latency in seconds, measured at the apigateway transport."),
		metric.WithUnit(unitSeconds),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instAPIGwOutboundLatency, err)
	}
	m.apigwInboundTotal, err = meter.Int64Counter(
		instAPIGwInbound,
		metric.WithDescription("Total number of inbound HTTP requests to the apigateway REST shim, labeled by connection, operation_id, method, status_class, and identity."),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instAPIGwInbound, err)
	}
	m.apigwInboundDuration, err = meter.Float64Histogram(
		instAPIGwInboundLatency,
		metric.WithDescription("Inbound HTTP request latency in seconds, measured at the apigateway REST shim, labeled by connection, operation_id, method, and status_class."),
		metric.WithUnit(unitSeconds),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instAPIGwInboundLatency, err)
	}
	m.auditEventsDropped, err = meter.Int64Counter(
		instAuditEventsDropped,
		metric.WithDescription("Total audit events lost by the bounded async writer: queue-full drops plus writes that failed or were abandoned at the per-write timeout (#884). A growing value means audit rows are being lost because the store cannot keep up; audit delivery is best-effort."),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instAuditEventsDropped, err)
	}
	m.rateLimited, err = meter.Int64Counter(
		instRateLimited,
		metric.WithDescription("Total authenticated tools/call requests refused by the per-user rate limiter (#929). A growing value means a principal is hitting the tool-call backstop and its excess calls are being shed before reaching the handler, audit pipeline, or upstream."),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instRateLimited, err)
	}
	m.rateLimitQueued, err = meter.Int64Counter(
		instRateLimitQueued,
		metric.WithDescription("Total tools/call requests from a script principal held by the per-user rate limiter until a token was available (#1534). A growing value means scheduled scripts are running against the sustained rate; they complete, delayed by the wait."),
	)
	if err != nil {
		return fmt.Errorf(instErrFmt, instRateLimitQueued, err)
	}
	if err := m.registerToolkitInstruments(meter); err != nil {
		return err
	}
	if err := m.registerIndexJobInstruments(meter); err != nil {
		return err
	}
	if err := m.registerWebhookInstruments(meter); err != nil {
		return err
	}
	if err := m.registerCallHandlers(meter); err != nil {
		return err
	}
	if err := m.registerWebhookTelemetry(meter); err != nil {
		return err
	}
	if err := m.registerHTTPInstruments(meter); err != nil {
		return err
	}
	if err := m.registerOutboundInstruments(meter); err != nil {
		return err
	}
	if err := m.registerDomainInstruments(meter); err != nil {
		return err
	}
	if err := m.registerBackgroundInstruments(meter); err != nil {
		return err
	}
	if err := m.registerDepInstruments(meter); err != nil {
		return err
	}
	if err := m.registerAppDBInstruments(meter); err != nil {
		return err
	}
	if err := m.registerPostgresInstruments(meter); err != nil {
		return err
	}
	if err := m.registerCapacityInstruments(meter); err != nil {
		return err
	}
	if err := m.registerAppDBHealthInstruments(meter); err != nil {
		return err
	}
	return m.registerDBPoolInstruments(meter)
}

// registerToolkitInstruments registers the Trino/S3/OAuth instruments
// (issue #461). Each instrument's construction is a closure; a single loop runs
// them and wraps the first failure, so there is one error path rather than one
// per instrument.
func (m *Metrics) registerToolkitInstruments(meter metric.Meter) error {
	regs := []func() error{
		func() error {
			v, err := meter.Int64Counter(instScriptRuns,
				metric.WithDescription("Total managed-script runs that reached a terminal state, labeled by script, trigger (schedule or tool), and status (succeeded, failed, skipped_overlap)."))
			m.scriptRunsTotal = v
			return wrapReg(instScriptRuns, err)
		},
		func() error {
			v, err := meter.Float64Histogram(instScriptRunDuration,
				metric.WithDescription("Managed-script run duration in seconds, from claim to terminal state, labeled by script."), metric.WithUnit(unitSeconds))
			m.scriptRunDuration = v
			return wrapReg(instScriptRunDuration, err)
		},
		func() error {
			v, err := meter.Int64UpDownCounter(instScriptRunsRunning,
				metric.WithDescription("Managed-script runs currently executing on this replica. A run that never returns to zero is a worker holding a lease it cannot finish."))
			m.scriptRunsRunning = v
			return wrapReg(instScriptRunsRunning, err)
		},
		func() error {
			v, err := meter.Int64Counter(instScriptMissedFires,
				metric.WithDescription("Total scheduled fires stepped over by the misfire policy, labeled by script. A rising value is an automation that is not keeping its cadence."))
			m.scriptMissedFires = v
			return wrapReg(instScriptMissedFires, err)
		},
		func() error {
			v, err := meter.Int64Counter(instScriptAdmissionRefusals,
				metric.WithDescription("Times a replica's run worker declined to claim another run while the queue held work, labeled by reason (ceiling, memory, cpu). A steady rate is a replica at capacity; the runs wait queued for this one or another replica."))
			m.scriptRefusals = v
			return wrapReg(instScriptAdmissionRefusals, err)
		},
		func() error {
			v, err := meter.Int64Counter(instScriptRunReclaims,
				metric.WithDescription("Managed-script runs found with an expired lease and no worker reporting, labeled by outcome: reexecuted (taken over by another worker) or failed (its reclaims were spent). A rising failed count is a run that kills its worker, most often by running out of memory."))
			m.scriptReclaims = v
			return wrapReg(instScriptRunReclaims, err)
		},
		func() error {
			v, err := meter.Float64Histogram(instScriptQueueWait,
				metric.WithDescription("Seconds a managed-script run waited in the queue between becoming due and being claimed."), metric.WithUnit(unitSeconds))
			m.scriptQueueWait = v
			return wrapReg(instScriptQueueWait, err)
		},
		func() error {
			v, err := meter.Int64Counter(instTrinoQueries,
				metric.WithDescription("Total Trino statements and metadata calls the platform sent to Trino, labeled by status and query_kind: the trino_* tools, the platform's own statements (table registration DDL, connection probes, exports, cost estimates) and the query provider's cross-enrichment reads. query_kind is the statement's leading keyword or the metadata call, never the SQL text."))
			m.trinoQueriesTotal = v
			return wrapReg(instTrinoQueries, err)
		},
		func() error {
			v, err := meter.Float64Histogram(instTrinoQueryDuration,
				metric.WithDescription("Trino query latency in seconds, labeled by query_kind."), metric.WithUnit(unitSeconds))
			m.trinoQueryDuration = v
			return wrapReg(instTrinoQueryDuration, err)
		},
		func() error {
			v, err := meter.Int64Counter(instS3Operations,
				metric.WithDescription("Total S3 operations performed by the S3 toolkit, labeled by operation and status."))
			m.s3OperationsTotal = v
			return wrapReg(instS3Operations, err)
		},
		func() error {
			v, err := meter.Float64Histogram(instS3OpDuration,
				metric.WithDescription("S3 operation latency in seconds, labeled by operation."), metric.WithUnit(unitSeconds))
			m.s3OpDuration = v
			return wrapReg(instS3OpDuration, err)
		},
		func() error {
			v, err := meter.Int64Counter(instOAuthIssuance,
				metric.WithDescription("Total OAuth token issuances, labeled by grant_type and status."))
			m.oauthIssuanceTotal = v
			return wrapReg(instOAuthIssuance, err)
		},
		func() error {
			v, err := meter.Int64Counter(instOAuthRefresh,
				metric.WithDescription("Total OAuth token refreshes, labeled by status."))
			m.oauthRefreshTotal = v
			return wrapReg(instOAuthRefresh, err)
		},
		func() error {
			v, err := meter.Float64Histogram(instOAuthRefreshLatency,
				metric.WithDescription("OAuth token refresh latency in seconds."), metric.WithUnit(unitSeconds))
			m.oauthRefreshDuration = v
			return wrapReg(instOAuthRefreshLatency, err)
		},
	}
	for _, fn := range regs {
		if err := fn(); err != nil {
			return err
		}
	}
	return nil
}

// Enabled reports whether the recorder is active. The middleware uses
// this only to skip building label sets when nothing will be
// recorded; Record methods themselves are nil-safe.
func (m *Metrics) Enabled() bool { return m != nil }

// Handler returns the /metrics HTTP handler. Returns http.NotFoundHandler
// when m is nil so cmd/main can mount the handler unconditionally, and nil
// when the recorder pushes over OTLP alone (OTEL_METRICS_EXPORTER=otlp),
// which is how NewListener knows there is nothing to serve.
func (m *Metrics) Handler() http.Handler {
	if m == nil {
		return http.NotFoundHandler()
	}
	if m.handler == nil {
		return nil
	}
	return m.handler
}

// Shutdown flushes the meter provider and releases resources. Safe to
// call on a nil receiver so cmd/main's shutdown path stays branch-free.
// Idempotent: the underlying OTel meter provider rejects a second
// Shutdown with "reader is shutdown", so subsequent calls return the
// first-call result (typically nil) instead of re-invoking the
// provider.
func (m *Metrics) Shutdown(ctx context.Context) error {
	if m == nil || m.shutdownFn == nil {
		return nil
	}
	m.shutdownOnce.Do(func() {
		if err := m.shutdownFn(ctx); err != nil {
			m.shutdownErr = fmt.Errorf("observability: meter provider shutdown: %w", err)
		}
	})
	return m.shutdownErr
}

// RecordToolCall records one tool-call observation. Nil-safe. The source
// label is on the call counter only: the duration histogram's bucket series
// would otherwise multiply by it.
func (m *Metrics) RecordToolCall(ctx context.Context, attrs ToolCallAttrs, duration time.Duration) {
	if m == nil {
		return
	}
	histSet := metric.WithAttributes(
		attribute.String(attrTool, attrs.Tool),
		attribute.String(attrToolkitKind, attrs.ToolkitKind),
		attribute.String(attrPersona, PersonaLabel(attrs.Persona)),
		attribute.String(attrStatusCategory, attrs.StatusCategory),
	)
	counterSet := metric.WithAttributes(
		attribute.String(attrTool, attrs.Tool),
		attribute.String(attrToolkitKind, attrs.ToolkitKind),
		attribute.String(attrPersona, PersonaLabel(attrs.Persona)),
		attribute.String(attrStatusCategory, attrs.StatusCategory),
		attribute.String(attrSource, SourceLabel(attrs.Source)),
	)
	m.toolCallsTotal.Add(ctx, 1, counterSet)
	m.toolCallDuration.Record(ctx, duration.Seconds(), histSet)
}

// SourceLabel bounds a call's source into a label value: an empty source,
// which only a call assembled outside the tool-call middleware carries,
// records MetricLabelUnknown.
func SourceLabel(source string) string {
	if source == "" {
		return MetricLabelUnknown
	}
	return source
}

// RecordEnrichmentBytes records the per-response cross-enrichment overhead in
// bytes, labeled by tool, toolkit_kind, and persona (issue #761). Status is
// deliberately omitted: enrichment only runs on successful results, so a status
// dimension would carry no signal. Nil-safe; callers skip the call when bytes
// is zero.
func (m *Metrics) RecordEnrichmentBytes(ctx context.Context, attrs ToolCallAttrs, bytes int) {
	if m == nil {
		return
	}
	m.enrichmentBytesTotal.Add(ctx, int64(bytes), metric.WithAttributes(
		attribute.String(attrTool, attrs.Tool),
		attribute.String(attrToolkitKind, attrs.ToolkitKind),
		attribute.String(attrPersona, PersonaLabel(attrs.Persona)),
	))
}

// RecordSessionResolution records one tool call labeled by how its session was
// resolved (source: explicit, transport, stdio, or none). Nil-safe.
func (m *Metrics) RecordSessionResolution(ctx context.Context, source string) {
	if m == nil {
		return
	}
	m.sessionResolutions.Add(ctx, 1, metric.WithAttributes(attribute.String(attrSource, source)))
}

// IncInflightToolCalls increments the in-flight gauge. Paired with
// DecInflightToolCalls in a defer at the tool-call middleware so the
// gauge cannot leak even on panic. Nil-safe.
func (m *Metrics) IncInflightToolCalls(ctx context.Context) {
	if m == nil {
		return
	}
	m.inflightToolCalls.Add(ctx, 1)
}

// DecInflightToolCalls decrements the in-flight gauge. Nil-safe.
func (m *Metrics) DecInflightToolCalls(ctx context.Context) {
	if m == nil {
		return
	}
	m.inflightToolCalls.Add(ctx, -1)
}

// RecordAPIGatewayOutbound records one outbound HTTP observation. The
// call counter carries the persona label; the duration histogram
// deliberately omits it so the bucket series do not multiply by the
// principal dimension, mirroring RecordAPIGatewayInbound's treatment of
// identity. Nil-safe.
func (m *Metrics) RecordAPIGatewayOutbound(ctx context.Context, attrs APIGatewayAttrs, duration time.Duration) {
	if m == nil {
		return
	}
	histSet := metric.WithAttributes(
		attribute.String(attrConnection, attrs.Connection),
		attribute.String(attrHTTPStatus, attrs.HTTPStatusClass),
		attribute.String(attrStatusCategory, attrs.StatusCategory),
		attribute.String(attrOperationID, PersonaLabel(attrs.OperationID)),
		attribute.String(attrMethod, PersonaLabel(attrs.Method)),
	)
	counterSet := metric.WithAttributes(
		attribute.String(attrConnection, attrs.Connection),
		attribute.String(attrHTTPStatus, attrs.HTTPStatusClass),
		attribute.String(attrStatusCategory, attrs.StatusCategory),
		attribute.String(attrPersona, PersonaLabel(attrs.Persona)),
		attribute.String(attrOperationID, PersonaLabel(attrs.OperationID)),
		attribute.String(attrMethod, PersonaLabel(attrs.Method)),
		attribute.String(attrIdentity, PersonaLabel(attrs.Identity)),
	)
	m.apigwOutboundTotal.Add(ctx, 1, counterSet)
	m.apigwOutboundDuration.Record(ctx, duration.Seconds(), histSet)
}

// RecordAPIGatewayInbound records one inbound REST-shim request
// observation. The request counter carries the identity label; the
// duration histogram deliberately omits it so the bucket series do not
// multiply by the identity dimension. Nil-safe.
func (m *Metrics) RecordAPIGatewayInbound(ctx context.Context, attrs APIGatewayInboundAttrs, duration time.Duration) {
	if m == nil {
		return
	}
	counterSet := metric.WithAttributes(
		attribute.String(attrConnection, attrs.Connection),
		attribute.String(attrOperationID, attrs.OperationID),
		attribute.String(attrMethod, attrs.Method),
		attribute.String(attrStatusClass, attrs.StatusClass),
		attribute.String(attrIdentity, attrs.Identity),
	)
	histSet := metric.WithAttributes(
		attribute.String(attrConnection, attrs.Connection),
		attribute.String(attrOperationID, attrs.OperationID),
		attribute.String(attrMethod, attrs.Method),
		attribute.String(attrStatusClass, attrs.StatusClass),
	)
	m.apigwInboundTotal.Add(ctx, 1, counterSet)
	m.apigwInboundDuration.Record(ctx, duration.Seconds(), histSet)
}

// Audit drop reasons, as RecordAuditEventDropped labels them (#1897).
const (
	// AuditDropQueueFull is an event refused because the writer's queue was
	// full or the writer was closing.
	AuditDropQueueFull = "queue_full"
	// AuditDropWriteFailed is an event whose store write returned an error.
	AuditDropWriteFailed = "write_failed"
	// AuditDropTimeout is an event whose store write was abandoned at the
	// per-write timeout or at shutdown.
	AuditDropTimeout = "timeout"
)

// RecordAuditEventDropped records one audit event lost by the bounded async
// writer, by reason: a queue-full drop, a write that failed, or one abandoned
// at the per-write timeout (issue #884, reason #1897). The tool and request
// dimensions live in the loss's slog line, not in a high-cardinality metric.
// Nil-safe, so the writer records unconditionally without an enabled check.
func (m *Metrics) RecordAuditEventDropped(ctx context.Context, reason string) {
	if m == nil {
		return
	}
	m.auditEventsDropped.Add(ctx, 1, metric.WithAttributes(attribute.String(attrReason, reason)))
}

// RecordRateLimited records one authenticated tools/call refused by the
// per-user rate limiter (issue #929). Like RecordAuditEventDropped it carries no
// labels — a single scalar is enough to alert on tool-call shedding, and the
// throttled identity and tool live in the refusal's slog line, not in a
// high-cardinality metric. Nil-safe, so the middleware records unconditionally
// without an enabled check.
func (m *Metrics) RecordRateLimited(ctx context.Context) {
	if m == nil {
		return
	}
	m.rateLimited.Add(ctx, 1)
}

// RecordRateLimitQueued records one tools/call from a script principal that the
// per-user rate limiter held until a token was available rather than refused
// (issue #1534). A queued call is not a refusal and is not counted as one; this
// counter is what lets an operator see that a deployment's scripts are running
// against the limit. Nil-safe, like RecordRateLimited.
func (m *Metrics) RecordRateLimitQueued(ctx context.Context) {
	if m == nil {
		return
	}
	m.rateLimitQueued.Add(ctx, 1)
}

// registeredPool pairs a *sql.DB with the bounded pool label it reports under.
type registeredPool struct {
	db   *sql.DB
	name string
}

// registerDBPoolInstruments creates the six DB-pool observable instruments and
// registers a single callback that, on each scrape, reads (*sql.DB).Stats() for
// every pool registered via RegisterDBPool. The callback is registered exactly
// once here; RegisterDBPool only appends to the observed set.
func (m *Metrics) registerDBPoolInstruments(meter metric.Meter) error {
	regs := []func() error{
		func() error {
			v, err := meter.Int64ObservableGauge(instDBPoolOpen,
				metric.WithDescription("Open connections in the database pool (in use + idle), labeled by pool."))
			m.dbPoolOpen = v
			return wrapReg(instDBPoolOpen, err)
		},
		func() error {
			v, err := meter.Int64ObservableGauge(instDBPoolInUse,
				metric.WithDescription("Connections currently in use, labeled by pool."))
			m.dbPoolInUse = v
			return wrapReg(instDBPoolInUse, err)
		},
		func() error {
			v, err := meter.Int64ObservableGauge(instDBPoolIdle,
				metric.WithDescription("Idle connections in the database pool, labeled by pool."))
			m.dbPoolIdle = v
			return wrapReg(instDBPoolIdle, err)
		},
		func() error {
			v, err := meter.Int64ObservableCounter(instDBPoolWaitCount,
				metric.WithDescription("Cumulative count of waits for a database connection, labeled by pool."))
			m.dbPoolWaitCnt = v
			return wrapReg(instDBPoolWaitCount, err)
		},
		func() error {
			v, err := meter.Float64ObservableCounter(instDBPoolWaitDuration,
				metric.WithDescription("Cumulative time blocked waiting for a database connection, in seconds, labeled by pool."),
				metric.WithUnit(unitSeconds))
			m.dbPoolWaitDur = v
			return wrapReg(instDBPoolWaitDuration, err)
		},
		func() error {
			v, err := meter.Int64ObservableGauge(instDBPoolMaxOpen,
				metric.WithDescription("The pool's open-connection ceiling (database.max_open_conns, 0 when unlimited), labeled by pool. db_pool_open_connections at this value is a pool every further query waits on (#1889)."))
			m.dbPoolMaxOpen = v
			return wrapReg(instDBPoolMaxOpen, err)
		},
	}
	for _, fn := range regs {
		if err := fn(); err != nil {
			return err
		}
	}
	if _, err := meter.RegisterCallback(m.observeDBPools,
		m.dbPoolOpen, m.dbPoolInUse, m.dbPoolIdle, m.dbPoolWaitCnt, m.dbPoolWaitDur, m.dbPoolMaxOpen); err != nil {
		return fmt.Errorf(instErrFmt, "db_pool callback", err)
	}
	return nil
}

// observeDBPools is the scrape-time callback that reports each registered
// pool's stats. Nil-safe receiver is not required (only registered when m != nil).
func (m *Metrics) observeDBPools(_ context.Context, o metric.Observer) error {
	m.dbMu.RLock()
	defer m.dbMu.RUnlock()
	for _, p := range m.dbPools {
		s := p.db.Stats()
		set := metric.WithAttributes(attribute.String(attrPool, p.name))
		o.ObserveInt64(m.dbPoolOpen, int64(s.OpenConnections), set)
		o.ObserveInt64(m.dbPoolInUse, int64(s.InUse), set)
		o.ObserveInt64(m.dbPoolIdle, int64(s.Idle), set)
		o.ObserveInt64(m.dbPoolWaitCnt, s.WaitCount, set)
		o.ObserveFloat64(m.dbPoolWaitDur, s.WaitDuration.Seconds(), set)
		o.ObserveInt64(m.dbPoolMaxOpen, int64(s.MaxOpenConnections), set)
	}
	return nil
}

// RegisterDBPool adds a *sql.DB to the set whose pool stats are reported on each
// scrape under the given pool label. Call once per managed handle at startup.
// Nil-safe (no-op when metrics are disabled or db is nil); ignores a duplicate
// pool name so a double-registration cannot double-observe the same series.
func (m *Metrics) RegisterDBPool(db *sql.DB, name string) {
	if m == nil || db == nil {
		return
	}
	m.dbMu.Lock()
	defer m.dbMu.Unlock()
	for _, p := range m.dbPools {
		if p.name == name {
			return
		}
	}
	m.dbPools = append(m.dbPools, registeredPool{db: db, name: name})
}

// ScriptRunAttrs identifies one managed-script run observation. Script is the
// script's NAME rather than its id, because a metric is read by a person: the
// cardinality is the number of scripts a deployment has, which is bounded by
// what humans wrote and reviewed.
type ScriptRunAttrs struct {
	Script  string
	Trigger string
	Status  string
}

// RecordScriptRun records one managed-script run reaching a terminal state.
// Nil-safe.
//
// It is recorded where the run finishes rather than where it is enqueued, so
// the count is of executions rather than intentions, and the duration is what
// the run actually took.
func (m *Metrics) RecordScriptRun(ctx context.Context, attrs ScriptRunAttrs, duration time.Duration) {
	if m == nil {
		return
	}
	m.scriptRunsTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String(attrScript, attrs.Script),
		attribute.String(attrTrigger, attrs.Trigger),
		attribute.String(attrStatus, attrs.Status),
	))
	m.scriptRunDuration.Record(ctx, duration.Seconds(),
		metric.WithAttributes(attribute.String(attrScript, attrs.Script)))
}

// ScriptRunStarted and ScriptRunFinished bracket a run executing on this
// replica. They are separate from RecordScriptRun because a run that never
// finishes never records one, and a worker wedged on a run is exactly what an
// operator needs to see. Nil-safe.
func (m *Metrics) ScriptRunStarted(ctx context.Context) {
	if m == nil {
		return
	}
	m.scriptRunsRunning.Add(ctx, 1)
}

// ScriptRunFinished is the other half of ScriptRunStarted.
func (m *Metrics) ScriptRunFinished(ctx context.Context) {
	if m == nil {
		return
	}
	m.scriptRunsRunning.Add(ctx, -1)
}

// RecordScriptAdmissionRefused records the run worker declining to claim
// another run, for the reason it gave (#1843). Nil-safe.
func (m *Metrics) RecordScriptAdmissionRefused(ctx context.Context, reason string) {
	if m == nil {
		return
	}
	m.scriptRefusals.Add(ctx, 1, metric.WithAttributes(attribute.String(attrReason, reason)))
}

// Reclaim outcomes, as RecordScriptRunReclaim labels them (#1860).
const (
	// ReclaimReexecuted is a run another worker took over and executes again.
	ReclaimReexecuted = "reexecuted"
	// ReclaimFailed is a run failed because its reclaims were spent.
	ReclaimFailed = "failed"
)

// RecordScriptRunReclaim counts one run found with its lease expired and no
// worker reporting, by what became of it (#1860). Nil-safe.
func (m *Metrics) RecordScriptRunReclaim(ctx context.Context, outcome string) {
	if m == nil {
		return
	}
	m.scriptReclaims.Add(ctx, 1, metric.WithAttributes(attribute.String(attrOutcome, outcome)))
}

// RecordScriptQueueWait records how long a claimed run waited after it became
// due. A negative wait (a clock skewed between replicas) is recorded as zero.
// Nil-safe.
func (m *Metrics) RecordScriptQueueWait(ctx context.Context, wait time.Duration) {
	if m == nil {
		return
	}
	m.scriptQueueWait.Record(ctx, max(wait, 0).Seconds())
}

// RecordScriptMissedFires records fires the misfire policy stepped over for one
// script. Nil-safe, and a no-op for zero, so the caller can hand it whatever
// the materializer counted.
func (m *Metrics) RecordScriptMissedFires(ctx context.Context, scriptName string, missed int) {
	if m == nil || missed <= 0 {
		return
	}
	m.scriptMissedFires.Add(ctx, int64(missed),
		metric.WithAttributes(attribute.String(attrScript, scriptName)))
}

// RecordTrinoQuery records one Trino query observation. status is one of the
// bounded status constants (see status.go); query_kind is a bounded label such
// as the SQL verb or the originating tool. Nil-safe.
func (m *Metrics) RecordTrinoQuery(ctx context.Context, status, queryKind string, duration time.Duration) {
	if m == nil {
		return
	}
	m.trinoQueriesTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String(attrStatus, status),
		attribute.String(attrQueryKind, queryKind),
	))
	m.trinoQueryDuration.Record(ctx, duration.Seconds(),
		metric.WithAttributes(attribute.String(attrQueryKind, queryKind)))
}

// RecordS3Operation records one S3 operation observation. operation is the S3
// tool/op name (list_buckets, get_object, ...); status is a bounded status
// constant. Nil-safe.
func (m *Metrics) RecordS3Operation(ctx context.Context, operation, status string, duration time.Duration) {
	if m == nil {
		return
	}
	m.s3OperationsTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String(attrOperation, operation),
		attribute.String(attrStatus, status),
	))
	m.s3OpDuration.Record(ctx, duration.Seconds(),
		metric.WithAttributes(attribute.String(attrOperation, operation)))
}

// RecordOAuthIssuance records one OAuth token issuance. grantType is the OAuth
// grant (authorization_code, client_credentials, refresh_token); status is a
// bounded status constant. Nil-safe.
func (m *Metrics) RecordOAuthIssuance(ctx context.Context, grantType, status string) {
	if m == nil {
		return
	}
	m.oauthIssuanceTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String(attrGrantType, grantType),
		attribute.String(attrStatus, status),
	))
}

// RecordOAuthRefresh records one OAuth token refresh outcome and its latency.
// status is a bounded status constant. Nil-safe.
func (m *Metrics) RecordOAuthRefresh(ctx context.Context, status string, duration time.Duration) {
	if m == nil {
		return
	}
	m.oauthRefreshTotal.Add(ctx, 1, metric.WithAttributes(attribute.String(attrStatus, status)))
	m.oauthRefreshDuration.Record(ctx, duration.Seconds())
}
