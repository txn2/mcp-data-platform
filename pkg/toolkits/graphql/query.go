package graphql

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/apigwmetrics"
	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/timeoutcap"
	"github.com/txn2/mcp-data-platform/internal/upstreamretry"
	"github.com/txn2/mcp-data-platform/pkg/observability"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// maxTimeoutSeconds bounds what a caller may ask for on one call. The
// connection's own call_timeout still applies and is the lower of the
// two.
const maxTimeoutSeconds = 600

// QueryInput is the parsed argument shape for graphql_query.
//
// Variables is raw because the schema admits two forms: the object a
// GraphQL client sends, and a string holding that object's JSON, which
// is what a client that stringifies structured arguments sends. Both
// reach the same upstream request (#1548).
type QueryInput struct {
	Connection     string          `json:"connection"`
	Query          string          `json:"query"`
	Variables      json.RawMessage `json:"variables,omitempty"`
	OperationName  string          `json:"operation_name,omitempty"`
	TimeoutSeconds int             `json:"timeout_seconds,omitempty"`
	Paginate       *PaginateInput  `json:"paginate,omitempty"`
}

// QueryOutput is what a caller gets back from one document.
type QueryOutput struct {
	Connection string `json:"connection"`
	// Kind is QUERY or MUTATION: the operation kind that executed, and
	// the method the persona rules authorized it under.
	Kind string `json:"kind"`
	// OperationName is the operation that ran, when the document named
	// one.
	OperationName string `json:"operation_name,omitempty"`
	// Operations are the dotted operation ids this document invoked,
	// the same ids graphql_discover reports and persona rules name.
	Operations []string `json:"operations,omitempty"`
	// Status is the HTTP status the endpoint answered with. It is
	// almost always 200, including for a failure: what decides the
	// outcome is upstream_error.
	Status int `json:"status"`
	// Data is the GraphQL data object, as sent. Present even alongside
	// errors: a partial result is preserved rather than discarded.
	Data json.RawMessage `json:"data,omitempty"`
	// Errors is the response's errors array, passed through unchanged.
	Errors []Error `json:"errors,omitempty"`
	// Extensions is the response's extensions object, passed through.
	Extensions map[string]any `json:"extensions,omitempty"`
	// UpstreamError reports a call that failed however it was
	// transported: a non-2xx, or a 200 carrying errors. It is what the
	// platform's audit, call catalog and metrics classify the call on.
	UpstreamError bool `json:"upstream_error"`
	// ValidationWarnings are the schema violations found in a
	// connection whose schema_validation is warn. Empty under strict,
	// where a violation refuses the call instead.
	ValidationWarnings []string `json:"validation_warnings,omitempty"`
	// DataBytes is the size of the data read.
	DataBytes int `json:"data_bytes"`
	// DataTruncated reports data cut or withheld because the rendered
	// result would exceed a model client's context budget
	// (tools.result_budget, #1878). A list in the data is cut on its items,
	// so what is shown stays valid JSON and data_items says how much of it
	// is shown (#1915); other data is withheld whole, since a JSON document
	// cut in half cannot be parsed. export_arguments carries the call that
	// streams it whole.
	DataTruncated bool `json:"data_truncated,omitempty"`
	// DataItems is how many of the list's items a cut shows (#1915).
	DataItems *DataItems `json:"data_items,omitempty"`
	// ExportArguments is the graphql_export call that writes this same
	// result to an asset, present when the data did not fit inline.
	ExportArguments map[string]any `json:"export_arguments,omitempty"`
	// Pagination reports a walk that ran.
	Pagination *PaginationReport `json:"pagination,omitempty"`
	// UpstreamBody is the start of the endpoint's answer, when it was not a
	// 2xx or not a GraphQL response: a proxy's error page, a 503 with a
	// sentence in it. Without it a failure carrying no errors array reads
	// as errors: null and nothing else (#2211). Secrets the connection
	// filled into the request are already redacted from it.
	UpstreamBody string `json:"upstream_body,omitempty"`
	// TransportError is the failure of a send the endpoint never answered:
	// refused, reset, a TLS failure, or the deadline passing first.
	TransportError string `json:"transport_error,omitempty"`
	// Error is the platform's error envelope on a transport failure, so a
	// caller branches on its code as on any other failed tool call.
	Error *callError `json:"error,omitempty"`
	// Advice says whether the same document is expected to get past the
	// endpoint later: a 429, or a 502, 503 or 504 to a query (a mutation
	// may have done part of its work before the failure), with the
	// Retry-After the endpoint named. A managed script's host waits on it.
	upstreamretry.Advice
	// TimeoutCap reports a timeout_seconds longer than the connection's
	// call_timeout, and the timeout applied in its place (#2210).
	timeoutcap.Cap
	// Note explains anything that changed the answer.
	Note string `json:"note,omitempty"`
}

// callError is the platform's error envelope as a result carries it.
type callError struct {
	Code     string `json:"code"`
	Category string `json:"category"`
	Message  string `json:"message"`
}

// queryTool describes graphql_query to the model.
func queryTool() *mcp.Tool {
	return &mcp.Tool{
		Name:  ToolQuery,
		Title: "Run a GraphQL Document",
		Description: "Execute a GraphQL query or mutation against a registered GraphQL connection. The " +
			"connection's credential is applied automatically; the model never handles it. Before anything " +
			"is sent the document is parsed, the operation to run is resolved (operation_name is required " +
			"when the document defines more than one), and it is validated against the schema the platform " +
			"read from this endpoint — a connection in strict mode refuses a document naming a field its " +
			"schema does not have, naming the connection and when its schema was read. Subscriptions and " +
			"__schema / __type selections are refused; call graphql_discover for the schema. " +
			"A GraphQL failure arrives as HTTP 200 with an errors array: the result reports upstream_error " +
			"and passes the errors through unchanged, with any partial data preserved. Pass paginate to " +
			"walk a paged connection in this one call and receive the merged array. Write the document with " +
			"graphql_discover, whose skeleton already validates. " + toolkit.CaptureRoute,
		InputSchema: querySchema,
		Annotations: toolkit.WriteAnnotations(true),
	}
}

// handleQuery serves graphql_query.
func (t *Toolkit) handleQuery(ctx context.Context, _ *mcp.CallToolRequest, in QueryInput) (*mcp.CallToolResult, any, error) {
	if pending := t.schemaPending(ctx, in.Connection); pending != nil {
		return pending, nil, nil
	}
	prepared, errMsg := t.prepare(ctx, in)
	if errMsg != "" {
		return toolkit.ErrorResult(errMsg), nil, nil
	}
	ctx, limit, capped := withCallTimeout(ctx, prepared.conn.cfg, in.TimeoutSeconds)
	defer limit.cancel()

	out, err := t.runPrepared(ctx, prepared, in.Paginate)
	if transport := (*TransportError)(nil); errors.As(err, &transport) {
		return transportResult(prepared, transport, limit.timeout, capped, callTimeoutOwner(in.TimeoutSeconds, capped))
	}
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	out.Cap = capped
	result := toolkit.JSONResult(out)
	stampAuditOutcome(result, classifyUpstream(out.Status, out.Errors, out.UpstreamError))
	return result, out, nil
}

// transportResult is graphql_query's answer to a send the endpoint never
// answered: a structured result naming the failure, marked failed, under the
// error code a caller and a script's host read as the upstream being
// unavailable (#2211). A send that ran out of time says how long it ran
// under and whose limit that was (#2210).
func transportResult(p prepared, failure *TransportError, timeout time.Duration, capped timeoutcap.Cap, owner string) (*mcp.CallToolResult, any, error) {
	msg, outcome := transportMessage(failure, timeout, capped, owner)
	out := &QueryOutput{
		Connection:     p.conn.cfg.ConnectionName,
		Kind:           string(p.doc.Kind()),
		OperationName:  p.doc.Operation.Name,
		Operations:     p.invoked,
		UpstreamError:  true,
		TransportError: msg,
		Error:          &callError{Code: upstreamretry.CodeUnavailable, Category: upstreamretry.CategoryUnavailable, Message: msg},
		Cap:            capped,
	}
	result := toolkit.JSONResult(out)
	result.IsError = true
	stampAuditOutcome(result, auditVerdict{outcome: outcome, message: msg})
	return result, out, nil
}

// prepared is one authorized, validated call, ready to send.
type prepared struct {
	conn      *conn
	doc       *gqlschema.Document
	variables map[string]any
	warnings  []string
	invoked   []string
}

// prepare parses, validates and authorizes a document. The returned
// string is the caller-facing refusal when it is not empty.
func (t *Toolkit) prepare(ctx context.Context, in QueryInput) (ready prepared, refusal string) {
	c, policy, refusal := t.resolve(ctx, in)
	if refusal != "" {
		return prepared{}, refusal
	}
	variables, err := decodeVariables(in.Variables)
	if err != nil {
		return prepared{}, err.Error()
	}
	doc, err := gqlschema.Parse(in.Query, in.OperationName)
	if err != nil {
		return prepared{}, err.Error()
	}
	if doc.HasIntrospectionSelection() {
		return prepared{}, gqlschema.ErrIntrospectionSelection.Error()
	}
	if depth := doc.Depth(); depth > c.cfg.MaxQueryDepth {
		return prepared{}, fmt.Sprintf(
			"this document selects %d levels deep; connection %q allows %d (max_query_depth). Select fewer nested levels, or ask an administrator to raise the limit.",
			depth, in.Connection, c.cfg.MaxQueryDepth)
	}
	warnings, refusal := t.checkSchema(c, doc)
	if refusal != "" {
		return prepared{}, refusal
	}
	if err := t.authorizeDocument(ctx, policy, c, doc); err != nil {
		return prepared{}, err.Error()
	}
	c.schemaMu.RLock()
	ops := c.operations
	c.schemaMu.RUnlock()
	return prepared{
		conn:      c,
		doc:       doc,
		variables: variables,
		warnings:  warnings,
		invoked:   doc.InvokedPaths(gqlschema.NewPathIndex(ops, doc.Kind())),
	}, ""
}

// resolve finds the connection a document is for and refuses one that
// cannot take a document. A connection with no schema is one of those:
// the operation index is what a document is reduced to and authorized
// under, and with none the reduction would fall back to the document's
// root fields, which no persona rule for this kind is written against
// (#1676). The refusal names the cause the connection recorded, the
// same one graphql_discover reports.
func (t *Toolkit) resolve(ctx context.Context, in QueryInput) (c *conn, policy RoutePolicy, refusal string) {
	if in.Connection == "" {
		return nil, nil, "connection is required"
	}
	if strings.TrimSpace(in.Query) == "" {
		return nil, nil, "query is required: pass the GraphQL document to execute (graphql_discover renders one)"
	}
	c, policy, ok := t.current(ctx, in.Connection)
	if !ok {
		return nil, nil, fmt.Sprintf(
			"connection %q not found (use list_connections to discover graphql connections)", in.Connection)
	}
	c.schemaMu.RLock()
	schema, schemaErr := c.schema, c.schemaErr
	c.schemaMu.RUnlock()
	if schema == nil {
		return nil, nil, noSchemaMessage(in.Connection, schemaErr)
	}
	return c, policy, ""
}

// checkSchema validates a document against the connection's schema.
// Under strict the violations are a refusal naming the connection and
// the schema's fetch time, so a caller working from a newer schema than
// the platform holds can see that is what happened. Under warn they are
// carried on the result instead.
func (*Toolkit) checkSchema(c *conn, doc *gqlschema.Document) (warnings []string, refusal string) {
	c.schemaMu.RLock()
	schema, fetchedAt := c.schema, c.fetchedAt
	c.schemaMu.RUnlock()
	violations := doc.Validate(schema)
	if len(violations) == 0 {
		return nil, ""
	}
	if c.cfg.SchemaValidation == SchemaValidationWarn {
		return violations, ""
	}
	return nil, fmt.Sprintf(
		"this document does not validate against the schema the platform holds for connection %q, read %s: %s. Call graphql_discover to see what this connection's schema exposes; an administrator can re-read the schema from Admin > Connections if the endpoint has changed.",
		c.cfg.ConnectionName, fetchedAt.UTC().Format(time.RFC3339), strings.Join(violations, "; "))
}

// runPrepared sends the document, walking pages when asked to.
func (t *Toolkit) runPrepared(ctx context.Context, p prepared, paginate *PaginateInput) (*QueryOutput, error) {
	out := &QueryOutput{
		Connection:         p.conn.cfg.ConnectionName,
		Kind:               string(p.doc.Kind()),
		OperationName:      p.doc.Operation.Name,
		Operations:         p.invoked,
		ValidationWarnings: p.warnings,
	}
	if len(p.warnings) > 0 {
		out.Note = "this connection's schema_validation is warn: the document was sent despite not validating against the stored schema."
	}
	// A document the schema does not know may name anything.
	if len(p.invoked) == 1 && len(p.warnings) == 0 {
		ctx = apigwmetrics.WithRequest(ctx, apigwmetrics.Request{Method: strings.ToUpper(out.Kind), Operation: p.invoked[0]})
	}
	if paginate != nil {
		return out, t.walkPages(ctx, p, *paginate, out)
	}
	res, err := t.execute(ctx, p.conn, request(p.doc, p.variables))
	if err != nil {
		return nil, err
	}
	if err := withinReadCap(p.conn, res); err != nil {
		return nil, err
	}
	applyExecution(out, res)
	return out, nil
}

// withinReadCap refuses an answer cut at the connection's read cap. A cut
// JSON document cannot be parsed, so returning it would report a
// malformed answer, or no data, under a call that looks as though it ran;
// every caller is told the size instead and pointed at the call that
// streams it (#1878).
func withinReadCap(c *conn, res *execution) error {
	if !res.truncated {
		return nil
	}
	return fmt.Errorf("graphql: the endpoint's answer is larger than connection %s's max_response_bytes (%d). "+
		"Call graphql_export with the same arguments to stream it into an asset, or raise max_response_bytes on the connection",
		c.cfg.ConnectionName, readLimit(c.cfg.MaxResponseBytes))
}

// request builds the wire body for one send. The document goes out as
// the caller wrote it: the platform never re-prints it, so a formatting
// quirk of theirs is never mistaken for a semantic change.
func request(doc *gqlschema.Document, vars map[string]any) graphQLRequest {
	return graphQLRequest{Query: doc.Raw, Variables: vars, OperationName: doc.Operation.Name}
}

// applyExecution copies one round trip's answer onto the result.
func applyExecution(out *QueryOutput, res *execution) {
	out.Status = res.status
	out.DataBytes = len(res.body)
	out.UpstreamError = res.upstreamFailed()
	out.Advice = upstreamretry.Advise(adviceMethod(out.Kind), res.status, res.header, time.Now())
	if res.parsed == nil || !is2xx(res.status) {
		out.UpstreamBody = upstreamBody(res.body)
	}
	if res.parsed == nil {
		out.Note = strings.TrimSpace(out.Note + " The endpoint's answer was not a GraphQL response; upstream_body holds the start of it.")
		return
	}
	out.Data = res.parsed.Data
	out.Errors = res.parsed.Errors
	out.Extensions = res.parsed.Extensions
}

// decodeVariables reads the variables argument in either form the
// schema admits: the object itself, or a string holding that object's
// JSON. A client that stringifies structured arguments sends the
// second, and refusing it would make the tool work for some clients and
// not others (#1548).
func decodeVariables(raw json.RawMessage) (vars map[string]any, err error) {
	if len(raw) == 0 {
		return nil, nil //nolint:nilnil // no variables is the absence, not a failure
	}
	var asObject map[string]any
	if err := json.Unmarshal(raw, &asObject); err == nil {
		return asObject, nil
	}
	var asString string
	if err := json.Unmarshal(raw, &asString); err != nil {
		return nil, errors.New("graphql: variables must be a JSON object, or a string holding one")
	}
	if strings.TrimSpace(asString) == "" {
		return nil, nil //nolint:nilnil // as above: an empty string carries no variables
	}
	if err := json.Unmarshal([]byte(asString), &asObject); err != nil {
		return nil, fmt.Errorf("graphql: variables was a string but does not hold a JSON object: %w", err)
	}
	return asObject, nil
}

// transportMessage is the sentence a transport failure is reported with,
// and the audit outcome it is recorded under. A failure on the deadline
// says how long the call ran under and whose limit that was (owner); the
// connection's call_timeout bounds every request on its own, so a send cut
// by it names it whatever deadline the caller set.
func transportMessage(failure *TransportError, timeout time.Duration, capped timeoutcap.Cap, owner string) (msg, outcome string) {
	msg = failure.Error()
	if !timeoutcap.IsTimeout(msg) {
		return msg, observability.OutcomeTransportErr
	}
	if strings.Contains(strings.ToLower(msg), "client.timeout exceeded") {
		owner = timeoutcap.CallTimeoutOwner
	}
	return fmt.Sprintf("graphql: calling %s %s", redactURL(failure.Endpoint), capped.TimedOut(timeout, owner)),
		observability.OutcomeUpstreamTimeout
}

// callTimeoutOwner names the limit one graphql_query ran under: the
// caller's timeout_seconds when it lowered the connection's, else the
// connection's call_timeout.
func callTimeoutOwner(requested int, capped timeoutcap.Cap) string {
	if requested > 0 && !capped.Capped() {
		return "the call's timeout_seconds"
	}
	return timeoutcap.CallTimeoutOwner
}

// adviceMethod is the HTTP method a document's retry advice is read as: a
// document is always POSTed, and what decides whether repeating it can change
// anything is its operation kind, so a query is read as the GET it behaves as
// and a mutation as the POST it is (#2211).
func adviceMethod(kind string) string {
	if kind == string(gqlschema.OperationMutation) {
		return http.MethodPost
	}
	return http.MethodGet
}

// boundedCall is the deadline one call runs under.
type boundedCall struct {
	timeout time.Duration
	cancel  context.CancelFunc
}

// withCallTimeout bounds one call. The caller may ask for less than the
// connection's call_timeout but never more: the connection's limit is
// the operator's, and a tool argument does not raise it. A longer ask is
// reported back as capped (#2210).
func withCallTimeout(ctx context.Context, cfg Config, seconds int) (context.Context, boundedCall, timeoutcap.Cap) {
	timeout, capped := timeoutcap.Apply(cmp.Or(cfg.CallTimeout, DefaultCallTimeout), min(seconds, maxTimeoutSeconds), timeoutcap.CappedByCallTimeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	return ctx, boundedCall{timeout: timeout, cancel: cancel}, capped
}

// maxUpstreamBody is the most of a failed answer's body a result quotes.
const maxUpstreamBody = 2048

// upstreamBody is the start of a body, cut at a rune boundary.
func upstreamBody(body []byte) string {
	s := strings.TrimSpace(string(body))
	if len(s) <= maxUpstreamBody {
		return s
	}
	cut := maxUpstreamBody
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

// is2xx reports a success status line.
func is2xx(status int) bool {
	return status >= http.StatusOK && status < http.StatusMultipleChoices
}
