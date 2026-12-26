package apibrowse

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/resultbudget"
	"github.com/txn2/mcp-data-platform/internal/toolrun"
)

// TryRequest is what a call from the portal sends.
type TryRequest struct {
	Values
	// Variables are the values of a GraphQL operation; its document is the one
	// the page shows.
	Variables map[string]any `json:"variables,omitempty"`
}

// How a call from the portal ended.
const (
	outcomeAnswered = "answered"
	outcomeFailed   = "failed"
	outcomeRefused  = "refused"
	outcomeHeld     = "held"
)

// TryAnswer is what came back. It holds nothing of the request, so no
// credential the portal signed in with is ever in it.
type TryAnswer struct {
	// Outcome is answered when the service said something, also when that is an
	// error. failed is a service that did not answer, refused a call the caller
	// may not make, and held one a person has to approve first.
	Outcome string `json:"outcome" enums:"answered,failed,refused,held" example:"answered"`
	// Status is what the service answered.
	Status int `json:"status,omitempty" example:"200"`
	// Message says why nothing came back.
	Message string `json:"message,omitempty"`
	Hint    string `json:"hint,omitempty"`
	Took    int64  `json:"took_ms" example:"212"`
	// Body is the answer: a value when the service sent JSON, else a text.
	// Missing when the answer is empty, or is a file.
	Body any `json:"body,omitempty" swaggertype:"object"`
	// Cut is set when the answer was longer than is shown.
	Cut   bool  `json:"cut"`
	Bytes int64 `json:"bytes" example:"2140"`
	// Approval is the request a held call filed, empty when none was filed.
	Approval string `json:"approval_id,omitempty"`
}

// call is the tool call an assistant would make for the same operation.
func (d *Detail) call(connection string, in TryRequest) (tool string, args map[string]any) {
	if d.Kind == kindGraphQL {
		variables := in.Variables
		if variables == nil {
			variables = map[string]any{}
		}
		return "graphql_query", map[string]any{"connection": connection, "query": d.Document, "variables": variables}
	}
	args = map[string]any{"connection": connection, "operation_id": d.ID}
	if d.Spec != "" {
		args["spec"] = d.Spec
	}
	if len(in.Path) > 0 {
		args["path_params"] = in.Path
	}
	for name, values := range map[string]map[string]any{"query_params": in.Query, "headers": in.Headers} {
		if len(values) > 0 {
			args[name] = maps.Clone(values)
		}
	}
	if in.Body != nil {
		args["body"] = in.Body
	}
	return "api_invoke_endpoint", args
}

// Runner calls a tool from the portal as the person who asks, through every
// layer an assistant's call passes: the persona, the approval rules, the
// limits and the audit log (#3425).
type Runner struct {
	Server  *mcp.Server
	Callers toolrun.Callers
}

func (n Runner) try(r *http.Request, tool string, args map[string]any) (TryAnswer, error) {
	ctx, own := resultbudget.Recorded(n.Callers.Own(r))
	session, done, err := toolrun.Open(ctx, n.Server)
	if err != nil {
		return TryAnswer{}, err
	}
	defer done()
	start := time.Now()
	res, err := session.CallTool(r.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	out := TryAnswer{Outcome: outcomeFailed, Took: time.Since(start).Milliseconds()}
	if err != nil {
		out.Message = "The call was not made. Try again."
		return out, nil
	}
	structured := res.StructuredContent
	if _, answered := own.Blocks(); answered && !res.IsError {
		structured = own.Structured()
	}
	out.read(res, structured)
	if out.Outcome == outcomeHeld {
		out.Approval = toolrun.AskApproval(context.WithoutCancel(r.Context()), session, tool, args, "Tried out on the page of the operation.")
	}
	return out, nil
}

// read tells what a tool result says.
func (a *TryAnswer) read(res *mcp.CallToolResult, structured any) {
	var is struct {
		Status        int             `json:"status"`
		Body          any             `json:"body"`
		BodyTruncated bool            `json:"body_truncated"`
		BodyBytes     int64           `json:"body_bytes"`
		Data          any             `json:"data"`
		Errors        []any           `json:"errors"`
		DataTruncated bool            `json:"data_truncated"`
		DataBytes     int64           `json:"data_bytes"`
		Message       string          `json:"error_message"`
		Error         json.RawMessage `json:"error"`
	}
	if raw, err := json.Marshal(structured); err == nil {
		_ = json.Unmarshal(raw, &is)
	}
	if is.Status > 0 {
		a.Outcome, a.Status, a.Body = outcomeAnswered, is.Status, is.Body
		a.Cut, a.Bytes = is.BodyTruncated || is.DataTruncated, max(is.BodyBytes, is.DataBytes)
		if a.Body == nil && (is.Data != nil || len(is.Errors) > 0) {
			body := map[string]any{"data": is.Data}
			if len(is.Errors) > 0 {
				body["errors"] = is.Errors
			}
			a.Body = body
		}
		return
	}
	a.refused(res, is.Error)
}

func (a *TryAnswer) refused(res *mcp.CallToolResult, raw json.RawMessage) {
	var why struct {
		Category string `json:"category"`
		Message  string `json:"message"`
		Hint     string `json:"hint"`
	}
	if json.Unmarshal(raw, &why) != nil {
		_ = json.Unmarshal(raw, &why.Message)
	}
	a.Message, a.Hint = why.Message, why.Hint
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			a.Message = cmp.Or(a.Message, text.Text)
		}
	}
	a.Message = cmp.Or(a.Message, "The service did not answer.")
	switch callnumbers.ReasonOf(why.Category) {
	case "approval":
		a.Outcome = outcomeHeld
	case "persona":
		a.Outcome = outcomeRefused
	}
}
