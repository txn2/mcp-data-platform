package scriptsession

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MaxToolResultBytes is the most one tool call hands a script (#3166),
// measured as the JSON the script is handed: the structured result, or the
// text of a tool that returns none. It is checked before the result is sent,
// so the transport's frame limit (mcp.DefaultMaxLineLength) is never reached
// and the session stays open for the run's next call.
const MaxToolResultBytes = MaxResourceReadBytes

// CodeResultTooLarge is the refusal of a tool result over the limit.
const CodeResultTooLarge = "result_too_large"

// maxFrameBytes is the largest result sent as it is: the transport's limit,
// less room for the message around it.
const maxFrameBytes = mcp.DefaultMaxLineLength - 64<<10

// limitedTransport is the server's end of a script's session, which replaces
// an answer the script cannot be handed with a failure saying so.
type limitedTransport struct {
	mcp.Transport
	// maxResult is the tool result limit, maxFrame the frame's.
	maxResult, maxFrame int
}

// Connect implements mcp.Transport.
func (t *limitedTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	conn, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the transport's own error, wrapped by Connect
	}
	return &limitedConn{Connection: conn, maxResult: t.maxResult, maxFrame: t.maxFrame}, nil
}

// limitedConn is limitedTransport's connection.
type limitedConn struct {
	mcp.Connection
	maxResult, maxFrame int
}

// Write implements mcp.Connection.
func (c *limitedConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	if resp, ok := msg.(*jsonrpc.Response); ok && len(resp.Result) > c.maxResult {
		msg = c.bounded(resp)
	}
	return c.Connection.Write(ctx, msg) //nolint:wrapcheck // the transport's own error, read by the session
}

// bounded is resp as the script can be sent it. A tool result within the limit
// whose text repeats it is sent without the text, which the script never
// reads beside a structured result; one over the limit becomes a failed
// result naming both sizes. An answer that is not a tool result is left to its
// own reader's limit, and replaced by an error only when the frame cannot
// carry it.
func (c *limitedConn) bounded(resp *jsonrpc.Response) *jsonrpc.Response {
	var res map[string]json.RawMessage
	if err := json.Unmarshal(resp.Result, &res); err != nil || res[fieldContent] == nil {
		return c.framed(resp)
	}
	size, structured := len(res[fieldContent]), res[fieldStructured]
	if len(structured) > 0 && !bytes.Equal(structured, []byte("null")) {
		size = len(structured)
		if string(res["isError"]) != "true" {
			res[fieldContent] = json.RawMessage("[]")
		}
	}
	if size > c.maxResult {
		return c.tooLarge(resp, size)
	}
	slim, err := json.Marshal(res)
	if err != nil || len(slim) > c.maxFrame {
		return c.tooLarge(resp, len(resp.Result))
	}
	return &jsonrpc.Response{ID: resp.ID, Result: slim, Extra: resp.Extra}
}

// The parts of a tools/call result bounded reads.
const (
	fieldContent    = "content"
	fieldStructured = "structuredContent"
)

// framed is an answer that is not a tool result, or an error when the frame
// cannot carry it.
func (c *limitedConn) framed(resp *jsonrpc.Response) *jsonrpc.Response {
	if len(resp.Result) <= c.maxFrame {
		return resp
	}
	return &jsonrpc.Response{ID: resp.ID, Error: &jsonrpc.Error{
		Code: jsonrpc.CodeInternalError, Message: fmt.Sprintf("the answer %s (%d bytes)", frameTooLarge, len(resp.Result)),
	}}
}

// tooLarge is the failed result a script is handed in place of one of size
// bytes. The call ran: only its answer is withheld.
func (c *limitedConn) tooLarge(resp *jsonrpc.Response, size int) *jsonrpc.Response {
	text := fmt.Sprintf("the tool ran, and its result is %d bytes, over the %d bytes one tool result may hand a script "+
		"(help: tool_result_max_bytes). Ask for less at a time: fewer rows or columns, or a smaller page", size, c.maxResult)
	env := refusalEnv(CodeResultTooLarge, text)
	env["result_bytes"], env["tool_result_max_bytes"] = size, c.maxResult
	result, err := json.Marshal(map[string]any{
		fieldContent:    []any{map[string]any{"type": "text", "text": text}},
		fieldStructured: map[string]any{"error": env},
		"isError":       true,
	})
	if err != nil {
		return &jsonrpc.Response{ID: resp.ID, Error: &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: text}}
	}
	return &jsonrpc.Response{ID: resp.ID, Result: result, Extra: resp.Extra}
}
