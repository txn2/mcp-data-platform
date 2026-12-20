package apigateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/apiresponse"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/membudget"
	"github.com/txn2/mcp-data-platform/internal/upstreamretry"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/observability"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// MemBudget is the shared in-flight memory budget (internal/membudget),
// the type the platform wires through SetMemBudget.
type MemBudget = membudget.Budget

// NewMemBudget returns a budget capping concurrently-committed body
// bytes at maxBytes; maxBytes <= 0 is unlimited.
func NewMemBudget(maxBytes int64) *MemBudget { return membudget.New(maxBytes) }

// Structured error codes the gateway emits for memory-protection
// rejections. They are carried in the "error" field of the tool-error
// JSON envelope so the REST shim (internal/httpserver/gatewayhttp) can map them to the
// correct HTTP status with the correct retry semantics:
//
//   - ErrCodeBodyTooLarge      -> 413 Payload Too Large  (non-retryable)
//   - ErrCodeBudgetExhausted   -> 429 Too Many Requests   (retryable)
//
// The split mirrors the #533/#534 retry discipline: a permanent
// size-limit rejection (413) must not be retried, while a transient
// budget-exhaustion rejection (429) is safe to retry with backoff.
const (
	// ErrCodeBodyTooLarge is returned by the raw passthrough path when
	// the upstream's declared Content-Length exceeds the configured
	// all-or-nothing limit, before any bytes are streamed to the
	// client, and by api_invoke_endpoint when a caller that is not a
	// model reads a response past the connection's max_response_bytes
	// (#1878): that caller is refused rather than handed a cut body.
	ErrCodeBodyTooLarge = "upstream_body_too_large"

	// ErrCodeBudgetExhausted is returned by the buffered tools
	// (api_invoke_endpoint, api_export) when reserving the response
	// buffer would push the process past its global in-flight memory
	// budget. The request is refused before the buffer is allocated.
	ErrCodeBudgetExhausted = "gateway_memory_budget_exhausted"

	// ErrCodeBodyNotInlineable is what the REST invoke route's caller is
	// answered when the upstream response is a binary / non-text body
	// (WithBinaryRefused), before the body is read. The REST shim maps it to
	// 415 (permanent, non-retryable). Every other caller gets the body's
	// description instead (#3195).
	ErrCodeBodyNotInlineable = "upstream_body_not_inlineable"
)

// budgetError is the typed error the buffered tools return when a body
// buffer reservation is refused. handleInvoke / handleExport detect it
// (errors.As) and render the structured 429 envelope; the REST shim
// maps that envelope to HTTP 429. It implements error so it can also
// flow through plain error returns.
type budgetError struct {
	limit      int64
	requested  int64
	inUse      int64
	connection string
	path       string
}

func (e *budgetError) Error() string {
	return fmt.Sprintf("%s: reserving %d bytes would exceed the gateway in-flight memory budget of %d (in use %d)",
		ErrCodeBudgetExhausted, e.requested, e.limit, e.inUse)
}

// result renders the budget rejection as a structured tool error whose
// "error" field is ErrCodeBudgetExhausted (so the REST classifier maps
// it to 429) plus the diagnostic byte counts and request coordinates.
func (e *budgetError) result() *mcp.CallToolResult {
	return structuredErrorResult(ErrCodeBudgetExhausted, map[string]any{
		"limit_bytes":     e.limit,
		"requested_bytes": e.requested,
		"in_use_bytes":    e.inUse,
		"connection":      e.connection,
		"path":            e.path,
	})
}

// bodyTooLargeResult renders the raw passthrough size rejection as a
// structured tool error whose "error" field is ErrCodeBodyTooLarge (so
// the REST classifier maps it to 413) plus the limit, the actual
// declared size, and the request coordinates.
func bodyTooLargeResult(connection, path string, limit, actual int64) *mcp.CallToolResult {
	return structuredErrorResult(ErrCodeBodyTooLarge, map[string]any{
		"limit_bytes":  limit,
		"actual_bytes": actual,
		"connection":   connection,
		"path":         path,
	})
}

// responseTooLargeError is the typed error api_invoke_endpoint returns
// when a response runs past the connection's read cap and the caller is
// not a model (#1878). A program parsing the response cannot read a cut
// one, so the call fails with 413 on the REST route rather than returning
// a prefix under a 200. declared is the upstream's Content-Length, or -1
// when it sent none.
type responseTooLargeError struct {
	connection string
	path       string
	limit      int64
	declared   int64
}

func (e *responseTooLargeError) Error() string {
	return fmt.Sprintf("%s: the upstream response is larger than the connection's max_response_bytes (%d)",
		ErrCodeBodyTooLarge, e.limit)
}

// result renders the refusal as a structured tool error whose "error"
// field is ErrCodeBodyTooLarge, which the REST shim maps to 413.
func (e *responseTooLargeError) result() *mcp.CallToolResult {
	fields := map[string]any{
		"limit_bytes": e.limit,
		"connection":  e.connection,
		"path":        e.path,
		fieldHint: "The response is larger than the most this connection reads of one response. Raise max_response_bytes " +
			"on the connection, or fetch it through a route that streams it: /invoke-raw on the REST gateway, or api_export.",
	}
	if e.declared > 0 {
		fields["actual_bytes"] = e.declared
	}
	return structuredErrorResult(ErrCodeBodyTooLarge, fields)
}

// binaryRefusedKey marks a context whose caller is refused a binary body.
type binaryRefusedKey struct{}

// WithBinaryRefused makes api_invoke_endpoint refuse a body that is not text
// (ErrCodeBodyNotInlineable) on this context rather than describe it. The REST
// invoke route sets it: its callers depend on the 415.
func WithBinaryRefused(ctx context.Context) context.Context {
	return context.WithValue(ctx, binaryRefusedKey{}, true)
}

// nonInlineableBodyError is the refusal of a binary body. size is the
// upstream's declared Content-Length, or -1 when it declared none.
type nonInlineableBodyError struct {
	connection  string
	path        string
	contentType string
	size        int64
}

func (e *nonInlineableBodyError) Error() string {
	return fmt.Sprintf("%s: response Content-Type %q cannot be returned inline", ErrCodeBodyNotInlineable, e.contentType)
}

// result renders the refusal as a structured tool error whose "error" field
// is ErrCodeBodyNotInlineable, which the REST shim maps to 415.
func (e *nonInlineableBodyError) result() *mcp.CallToolResult {
	fields := map[string]any{
		"connection":   e.connection,
		"path":         e.path,
		"content_type": e.contentType,
		fieldHint:      "This is a binary/non-text response that cannot be returned inline. Retrieve it through the gateway's raw passthrough route, /invoke-raw.",
	}
	if e.size >= 0 {
		fields["size_bytes"] = e.size
	}
	return structuredErrorResult(ErrCodeBodyNotInlineable, fields)
}

// binary is the answer to a call whose body is not text: the status and
// headers a text answer carries, and the body's size and digest, counted as
// it is read and never held (#3195). The connection's read cap bounds the
// count. The REST route is refused before the body is read.
func (p execParams) binary(resp *http.Response, start time.Time) (InvokeOutput, error) {
	contentType := resp.Header.Get(headerContentType)
	if p.refuseBinary {
		slog.Warn("apigateway: refusing to inline non-text response body",
			logKeyConnection, p.connection, keyPath, callargs.Path(p.req.Context(), p.path),
			"content_type", contentType, "content_length", resp.ContentLength)
		return InvokeOutput{}, &nonInlineableBodyError{connection: p.connection, path: p.path, contentType: contentType, size: resp.ContentLength}
	}
	most := readLimit(p.maxBytes)
	size, sum, err := apiresponse.Count(resp.Body, most)
	out := InvokeOutput{
		Status: resp.StatusCode, Headers: selectResponseHeaders(resp.Header), DurationMs: time.Since(start).Milliseconds(),
	}
	if err != nil {
		out.Error = err.Error()
		return out, nil
	}
	out.BodyBytes, out.Pagination = size, detectPagination(resp.Header, nil)
	out.Advice = upstreamretry.Advise(p.req.Method, resp.StatusCode, resp.Header, time.Now())
	if size > 0 { // a HEAD names a type and sends no body
		out.Binary = &apiresponse.Binary{ContentType: contentType, SHA256: sum, AtLeast: sum == ""}
	}
	return out, nil
}

// binaryNote says a body was left out, and how a body worth having is got.
func binaryNote(worth, hasExport bool) string {
	switch {
	case !worth:
		return "The body is not text, so it was left out."
	case hasExport:
		return "The body is not text, so it was left out. api_export with export_arguments plus a name files it as an asset."
	default:
		return "The body is not text, so it was left out. The gateway's REST route /invoke-raw streams it."
	}
}

// structuredErrorResult builds an IsError CallToolResult whose JSON
// body is {"error": code, ...fields}. The code occupies the same
// "error" field the plain errorResult helper uses, so existing
// consumers that read {"error": ...} keep working while the extra
// diagnostic fields ride alongside for callers that want them.
func structuredErrorResult(code string, fields map[string]any) *mcp.CallToolResult {
	// Sized from the fields alone rather than fields+1: a capacity hint is
	// advisory, the one extra key costs at most a single growth on a map of
	// four, and arithmetic on a length in an allocation is what
	// go/allocation-size-overflow refuses.
	payload := make(map[string]any, len(fields))
	payload["error"] = code
	maps.Copy(payload, fields)
	b, err := wirejson.Marshal(payload)
	if err != nil {
		// code is a fixed literal, so this cannot realistically fail;
		// fall back to the bare envelope rather than dropping IsError.
		b = []byte(`{"error":"` + code + `"}`)
	}
	res := &mcp.CallToolResult{
		IsError:           true,
		Content:           []mcp.Content{&mcp.TextContent{Text: string(b)}},
		StructuredContent: contractEnvelope(code, fields),
	}
	res.SetError(refusal{code: code})
	return res
}

// contractEnvelope is the structured content a refusal carries: the
// platform's error contract under "error" -- code, category, message,
// hint -- beside the diagnostic fields. A result that already carries the
// contract is left as it is by the platform's error-contract middleware,
// which otherwise rewrites a bare error result's text and drops every
// field but the message. The text is kept as the {"error": code, ...}
// object because the REST shim reads the fields from it: without this, a
// 413 or 429 reached a REST caller carrying no limit_bytes (#1878).
func contractEnvelope(code string, fields map[string]any) map[string]any {
	hint, _ := fields[fieldHint].(string)
	envelope := make(map[string]any, len(fields))
	for k, v := range fields {
		if k != fieldHint {
			envelope[k] = v
		}
	}
	envelope["error"] = map[string]any{
		"code":     code,
		"category": errCategoryToolError,
		"message":  code,
		fieldHint:  hint,
	}
	return envelope
}

// fieldHint is the key a refusal's corrective guidance is carried under,
// in the text object and in the contract envelope alike.
const fieldHint = "hint"

// errCategoryToolError is the error contract's category for a tool that
// failed on its own terms, the one the error-contract middleware assigns a
// result it cannot classify. Spelled here because this package cannot
// import pkg/middleware, which imports the toolkits.
const errCategoryToolError = "tool_error"

// refusal is the error a structured refusal is stamped with, so audit and
// metrics read its category as they read one the error contract stamps.
type refusal struct{ code string }

// Error is the refusal's code.
func (r refusal) Error() string { return r.code }

// ErrorCategory is the error contract's category for the refusal.
func (refusal) ErrorCategory() string { return errCategoryToolError }

// ErrorCode is the refusal's stable code.
func (r refusal) ErrorCode() string { return r.code }

// budgetOrErrorResult renders a run error from a buffered tool as either a
// structured refusal (budget exhaustion, which the REST shim maps to 429, a
// response past the read cap to 413, a binary body to 415) or a plain error
// result. Shared by handleInvoke and handleExport
// so the two call sites classify a *budgetError identically.
func budgetOrErrorResult(err error) *mcp.CallToolResult {
	var be *budgetError
	if errors.As(err, &be) {
		return be.result()
	}
	var tl *responseTooLargeError
	if errors.As(err, &tl) {
		return tl.result()
	}
	if nb, ok := errors.AsType[*nonInlineableBodyError](err); ok {
		return nb.result()
	}
	res := toolkit.ErrorResult(err.Error())
	var te *transportError
	if errors.As(err, &te) {
		// The same outcome an api_invoke_endpoint transport failure is
		// stamped with, which the error contract reads as an upstream that
		// did not answer (#1859).
		res.Meta = mcp.Meta{observability.MetaAuditOutcome: te.outcome()}
	}
	return res
}

// transportError is an upstream that could not be reached or did not answer
// in time, as opposed to one that answered with a failure.
type transportError struct{ msg string }

func (e *transportError) Error() string { return e.msg }

// outcome is the audit outcome the failure is classified as.
func (e *transportError) outcome() string {
	return ClassifyInvokeOutcome(InvokeOutput{Error: e.msg})
}
