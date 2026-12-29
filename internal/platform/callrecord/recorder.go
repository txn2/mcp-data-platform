package callrecord

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord/calltarget"
	"github.com/txn2/mcp-data-platform/internal/requestbody"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// Tool names the catalog records. They are the platform's data-access verbs:
// the two that run a statement, the two that stream a result to an asset, and
// the one that invokes an upstream API. Everything else a toolkit offers —
// browsing a catalog, describing a table, listing endpoints — is discovery, and
// a record of it would be a record of nothing worth running again.
const (
	toolTrinoQuery    = "trino_query"
	toolTrinoExecute  = "trino_execute"
	toolTrinoExport   = "trino_export"
	toolAPIInvoke     = "api_invoke_endpoint"
	toolAPIExport     = "api_export"
	toolGraphQLQuery  = "graphql_query"
	toolGraphQLExport = "graphql_export"
)

// recordedTools maps a tool name to the kind of record it produces.
var recordedTools = map[string]string{
	toolTrinoQuery:    KindSQL,
	toolTrinoExecute:  KindSQL,
	toolTrinoExport:   KindSQL,
	toolAPIInvoke:     KindAPI,
	toolAPIExport:     KindAPI,
	toolGraphQLQuery:  KindGraphQL,
	toolGraphQLExport: KindGraphQL,
}

// KindForTool returns the record kind a tool produces, or "" when the tool is
// not one the catalog records.
func KindForTool(tool string) string { return recordedTools[tool] }

// URNBuilder turns a table reference into the dataset URN the catalog knows it
// by, applying the connection's platform and catalog mapping. It is the same
// function the reflexive-capture path takes (middleware.URNBuilder); declared
// here so this package does not import the middleware that will later read it.
//
// The connection is named by kind and name together. A name alone is ambiguous
// where a deployment carries it across kinds, and the target it produced then
// named a platform the statement never ran against (#1384); the audit event
// this recorder reads carries the kind alongside the name.
type URNBuilder func(connectionKind, connection, catalog, schema, table string) string

// OperationRefBuilder names the catalog dataset an api call's operation is
// cataloged as (mcp:dataset:(api,<instance>,<operation id>)), resolving a call
// addressed by method and path to the operation it matched. It returns "" when
// the call resolves to no operation the connection's specs name (#2384).
type OperationRefBuilder func(ctx context.Context, connection, method, path, operationID string) string

// Option configures a Recorder.
type Option func(*Recorder)

// WithOperationRefs gives the recorder the builder that adds an api call's
// catalog dataset to its targets, so an entity lookup on the operation's
// dataset finds the calls made to it. Without it an api record carries only
// its resource target.
func WithOperationRefs(b OperationRefBuilder) Option {
	return func(r *Recorder) { r.opRef = b }
}

// Recorder catalogs data-access calls as they are audited.
//
// It is a decorator over the audit store rather than a middleware of its own,
// for two reasons. The audit event is the complete record of a call — its id,
// its purpose, its outcome, its duration, its arguments after the redaction
// policy has been applied — so a middleware would be reassembling what already
// exists. And the platform's audit writer is asynchronous, so a decorator here
// does its work on the writer's drain goroutine: cataloging a query costs the
// query nothing.
//
// A failure to record is logged and swallowed. The catalog is derived from the
// audit log; losing an entry costs a query its place in the catalog, and must
// never cost the audit row it was derived from.
type Recorder struct {
	inner    audit.Logger
	store    Store
	urn      URNBuilder
	opRef    OperationRefBuilder
	excluded Exclusion
}

// NewRecorder wraps an audit store so every data-access call it records is also
// cataloged. A nil store returns the audit logger unchanged, which is what a
// deployment without the catalog gets.
//
// excluded is the rule for which calls are machinery and are not cataloged: the
// personas the deployment named, and every managed script run. Its zero value
// names no persona and still excludes runs (see exclusion.go).
func NewRecorder(inner audit.Logger, store Store, urn URNBuilder, excluded Exclusion, opts ...Option) audit.Logger {
	if store == nil {
		return inner
	}
	r := &Recorder{inner: inner, store: store, urn: urn, excluded: excluded}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Log writes the audit event, then catalogs it when it is a data-access call.
// The audit write goes first and its error is returned unchanged: audit is the
// system of record, and the catalog is a reader of it.
func (r *Recorder) Log(ctx context.Context, event audit.Event) error {
	err := r.inner.Log(ctx, event)
	r.keep(ctx, event)
	// The audit store's error is the caller's to interpret; wrapping it here
	// would make this decorator look like the failure.
	return err
}

// LogBatch writes the audit events. Follow catalogs each (#3700).
func (r *Recorder) LogBatch(ctx context.Context, events []audit.Event) error {
	return audit.LogBatch(ctx, r.inner, events)
}

// Follow catalogs an event LogBatch wrote when it is a data-access call.
func (r *Recorder) Follow(ctx context.Context, event audit.Event) {
	audit.Follow(ctx, r.inner, event)
	r.keep(ctx, event)
}

func (r *Recorder) keep(ctx context.Context, event audit.Event) {
	if rec, ok := r.recordFrom(ctx, event); ok {
		r.catalog(ctx, rec)
	}
}

// Query passes through to the audit store.
func (r *Recorder) Query(ctx context.Context, filter audit.QueryFilter) ([]audit.Event, error) {
	return r.inner.Query(ctx, filter)
}

// Close passes through to the audit store, which owns the connection.
func (r *Recorder) Close() error { return r.inner.Close() }

// catalog stores the record and credits whatever it re-ran.
func (r *Recorder) catalog(ctx context.Context, rec Record) {
	// The write and the reuse credit are each an operation with a span under
	// the call the audit event describes (#1898).
	opCtx, op := opsobs.Start(ctx, opsobs.OpCallRecord)
	err := r.store.Insert(opCtx, rec)
	op.End(opCtx, err)
	if err != nil {
		slog.WarnContext(ctx, "call catalog: record not stored",
			"tool", rec.ToolName, "event_id", rec.EventID, "error", err)
		return
	}
	if !rec.Success {
		// A failed call re-ran nothing, so there is nothing to credit. The
		// store enforces this too (its Store contract is reachable from
		// elsewhere); skipping here saves a round trip per failed query.
		return
	}
	opCtx, op = opsobs.Start(ctx, opsobs.OpCallReuse)
	_, err = r.store.CreditReuse(opCtx, rec)
	op.End(opCtx, err)
	if err != nil {
		slog.WarnContext(ctx, "call catalog: reuse not credited",
			"tool", rec.ToolName, "event_id", rec.EventID, "error", err)
	}
}

// recordFrom builds the record one audit event describes, and reports whether
// the event is a call the catalog keeps. An event with no id is not kept: the
// id is what an agent cites and what an asset records, so a record without one
// could never be referenced. Neither is a call the exclusion rule calls
// machinery -- a persona the deployment declared (#1614) or a managed script
// run (#1624) -- whichever tool it called: the question the catalog answers is
// not asked of an automated system's traffic.
func (r *Recorder) recordFrom(ctx context.Context, ev audit.Event) (Record, bool) {
	kind := KindForTool(ev.ToolName)
	// A call answered with input requests (#2586) or recorded by a planned
	// run (#2438) ran nothing: it is not a call anyone could re-run or cite.
	if kind == "" || ev.ID == "" || ev.RanNothing() || r.excluded.Excludes(ev.Persona, ev.Source) {
		return Record{}, false
	}
	rec := Record{
		EventID:       ev.ID,
		Kind:          kind,
		ToolName:      ev.ToolName,
		Connection:    ev.Connection,
		Purpose:       ev.Purpose,
		UserID:        ev.UserID,
		UserEmail:     ev.UserEmail,
		SessionID:     ev.SessionID,
		Persona:       ev.Persona,
		Success:       ev.Success,
		ErrorMessage:  ev.ErrorMessage,
		DurationMS:    ev.DurationMS,
		ResponseChars: ev.ResponseChars,
		CreatedAt:     ev.Timestamp.UTC(),

		ArgumentsNotKept: ev.ArgumentsNotKept,
		WorkEnded:        ev.WorkEnded,
	}
	switch kind {
	case KindSQL:
		r.describeSQL(&rec, ev.ToolkitKind, ev.Parameters)
	case KindGraphQL:
		describeGraphQL(&rec, ev.Parameters)
	default:
		describeAPI(&rec, ev.Parameters)
		r.addOperationRef(ctx, &rec)
	}
	return rec, true
}

// describeGraphQL fills in the document, the operation kind, and what it
// addressed. The document is the statement: it is what a reader re-runs, the
// same way a SQL record's statement is. The operation kind is the method,
// because QUERY and MUTATION are what say whether the call only read.
//
// The fields the document selects are its targets. They are read from the
// document itself rather than from a schema, so a record is described the same
// whether or not the connection's schema is still loaded; a namespaced schema's
// deeper operation id is not resolvable here, and the root field it descends
// from is the honest answer at this layer.
func describeGraphQL(rec *Record, params map[string]any) {
	document := stringParam(params, "query")
	rec.Statement = document
	rec.OperationID = stringParam(params, "operation_name")
	rec.Method, rec.Path, rec.Targets = calltarget.GraphQL(rec.Connection, document, rec.OperationID)
}

// describeSQL fills in the statement and the datasets it reads. Both come from
// the arguments the audit row kept, so a deployment that disables parameter
// capture catalogs the call without its statement rather than not at all: the
// purpose, the connection and the outcome are still worth having.
func (r *Recorder) describeSQL(rec *Record, connectionKind string, params map[string]any) {
	rec.Statement = stringParam(params, "sql")
	rec.Targets = calltarget.SQL(r.urn, connectionKind, rec.Connection, rec.Statement)
}

// describeAPI fills in the request line and the endpoint the call addressed.
func describeAPI(rec *Record, params map[string]any) {
	rec.Method = strings.ToUpper(stringParam(params, "method"))
	rec.Path = stringParam(params, "path")
	rec.OperationID = stringParam(params, "operation_id")
	if rec.ArgumentsNotKept {
		// The path values that tell two calls to one operation apart are not
		// kept, so the record names no resource and is never compared with
		// another; a path nothing in the catalog matches is not kept either.
		if rec.Path == callargs.Marker {
			rec.Path = ""
		}
		return
	}
	rec.FilesSent = filesSent(params)
	target := calltarget.API(rec.Connection, rec.Method, rec.Path, rec.OperationID,
		stringMapParam(params, "path_params"))
	if target != "" {
		rec.Targets = []string{target}
	}
}

// auditResult is where an audit event's parameters hold what the tool reported
// of its result.
const auditResult = "result"

// filesSent is the stored files the gateway reported the call sent (#3201).
// The event may have been through the audit spool, so the value is read as
// JSON whatever it is held as.
func filesSent(params map[string]any) []requestbody.Sent {
	facts, _ := params[auditResult].(map[string]any)
	raw, err := json.Marshal(facts[requestbody.AuditKey])
	if err != nil {
		return nil
	}
	return decodeFilesSent(raw)
}

// addOperationRef adds the catalog dataset of the operation an api call
// addressed to its targets, beside the resource target describeAPI set. The
// resource target is what tells two calls to one operation with different path
// values apart, and supersession compares the whole target list, so adding the
// operation's dataset to both leaves that comparison as it was while a lookup
// by the dataset's reference now finds the call (#2384). A call with no
// resource target is left without one: it could not be told apart from
// another call to the same operation, and the operation's dataset alone would
// make the two compare as one.
func (r *Recorder) addOperationRef(ctx context.Context, rec *Record) {
	if r.opRef == nil || len(rec.Targets) == 0 {
		return
	}
	if ref := r.opRef(ctx, rec.Connection, rec.Method, rec.Path, rec.OperationID); ref != "" {
		rec.Targets = append(rec.Targets, ref)
	}
}

// stringParam reads one string argument off a recorded parameter map.
func stringParam(params map[string]any, key string) string {
	v, _ := params[key].(string)
	return v
}

// stringMapParam reads one map-valued argument off a recorded parameter map.
// Both shapes an argument reaches here in are read: the typed map a toolkit
// declares, and the map[string]any a JSON round trip leaves behind.
func stringMapParam(params map[string]any, key string) map[string]string {
	switch raw := params[key].(type) {
	case map[string]string:
		return raw
	case map[string]any:
		out := make(map[string]string, len(raw))
		for name, value := range raw {
			if s, ok := value.(string); ok {
				out[name] = s
			}
		}
		return out
	default:
		return nil
	}
}

// Verify interface compliance: the recorder stands where the audit store does.
var (
	_ audit.BatchLogger = (*Recorder)(nil)
	_ audit.Follower    = (*Recorder)(nil)
)
