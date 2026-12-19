package callargs

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MetaFailure is the _meta key a failed call's result carries the stored form
// of its error under, when its arguments are not kept: what a script's run
// stores of the failure, while the script reads the whole of it.
const MetaFailure = "stored_failure"

const methodToolsCall = "tools/call"

// Middleware marks each tools/call whose arguments are not kept, so every
// layer below -- tracing, audit, the call handlers, the tasks, the gateway
// itself -- reads one decision, made before the call runs. It sits outside all
// of them. A setting changed while a call runs does not change what is kept of
// that call.
func Middleware(policy Policy) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method != methodToolsCall {
				return next(ctx, method, req)
			}
			c := requested(ctx, policy, req)
			if c == nil && From(ctx) == nil {
				return next(ctx, method, req)
			}
			// A call a handler's script makes while it decides one whose
			// arguments are not kept is a call of its own: With(ctx, nil).
			result, err := next(With(ctx, c), method, req)
			if c == nil {
				return result, err
			}
			c.stamp(result)
			return result, c.marked(err)
		}
	}
}

// stamp puts the stored form of a failed result's error in its _meta.
func (c *Call) stamp(result mcp.Result) {
	ctr, ok := result.(*mcp.CallToolResult)
	if !ok || ctr == nil || !ctr.IsError {
		return
	}
	if ctr.Meta == nil {
		ctr.Meta = mcp.Meta{}
	}
	ctr.Meta[MetaFailure] = c.Failure(UpstreamStatus(ctr))
}

// marked is a protocol error carrying the stored form of itself in its data,
// as a failed result carries it in its _meta: a refusal of a call's arguments
// against the tool's schema quotes them.
func (c *Call) marked(err error) error {
	if err == nil {
		return nil
	}
	wire := &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: err.Error()}
	data := map[string]any{}
	if given, ok := errors.AsType[*jsonrpc.Error](err); ok {
		wire.Code = given.Code
		_ = json.Unmarshal(given.Data, &data) // data that is no object is the key alone
	}
	if data == nil {
		data = map[string]any{}
	}
	data[MetaFailure] = c.Failure(0)
	wire.Data, _ = json.Marshal(data) // a decoded object and a string always encode
	return wire
}

// StoredFailure is what may be stored of a protocol error whose own message
// may not be, "" for one that may be stored as it is.
func StoredFailure(err error) string {
	var wire *jsonrpc.Error
	if !errors.As(err, &wire) || len(wire.Data) == 0 {
		return ""
	}
	var data map[string]any
	if json.Unmarshal(wire.Data, &data) != nil {
		return ""
	}
	stored, _ := data[MetaFailure].(string)
	return stored
}

// requested is the policy's answer for the call req makes.
func requested(ctx context.Context, policy Policy, req mcp.Request) *Call {
	params, ok := req.GetParams().(*mcp.CallToolParamsRaw)
	if !ok || params == nil || len(params.Arguments) == 0 {
		return nil
	}
	var args map[string]any
	if err := json.Unmarshal(params.Arguments, &args); err != nil {
		if Sends(params.Name) {
			return Unreadable()
		}
		return nil
	}
	return policy.Of(ctx, params.Name, args)
}

// MetaStatus is the _meta key a gateway's result carries the upstream's HTTP
// status under, an int, when the upstream answered: what the records of a call
// whose arguments are not kept say of a failure in place of its message.
const MetaStatus = "audit_status"

// UpstreamStatus is the upstream's HTTP status a result was stamped with, 0
// when the upstream did not answer.
func UpstreamStatus(res *mcp.CallToolResult) int {
	if res == nil {
		return 0
	}
	switch n := res.Meta[MetaStatus].(type) {
	case int:
		return n
	case float64:
		return int(n)
	}
	return 0
}
