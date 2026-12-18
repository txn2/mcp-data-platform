package scriptsession

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkit"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// sizedServer answers "structured" with a structured result of exactly the
// bytes asked for, repeated as text the way the query tools repeat theirs,
// "text" with a text alone, and serves one resource past the frame.
func sizedServer(t *testing.T) *SessionCaller {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	add := func(name string, answer func(size int) *mcp.CallToolResult) {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var in struct{ Size int }
				err := json.Unmarshal(req.Params.Arguments, &in)
				return answer(in.Size), err //nolint:wrapcheck // the test's own arguments
			})
	}
	add("structured", func(size int) *mcp.CallToolResult {
		body := `{"v":"` + strings.Repeat("x", size-len(`{"v":""}`)) + `"}`
		return &mcp.CallToolResult{StructuredContent: json.RawMessage(body), Content: []mcp.Content{&mcp.TextContent{Text: body}}}
	})
	add("text", func(size int) *mcp.CallToolResult {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", size)}}}
	})
	server.AddResource(&mcp.Resource{URI: "mcp://user/jane/big.txt", Name: "big.txt"},
		func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, Text: strings.Repeat("x", mcp.DefaultMaxLineLength+1)}}}, nil
		})
	caller, closeFn, err := Connect(context.Background(), server, "test")
	require.NoError(t, err)
	t.Cleanup(closeFn)
	return caller
}

// TestCallTool_ResultSizeLimit is #3166: a result at the limit arrives whole,
// one past it fails naming both sizes, and either way the session answers the
// next call.
func TestCallTool_ResultSizeLimit(t *testing.T) {
	ctx := context.Background()
	caller := sizedServer(t)
	call := func(tool string, size int) (map[string]any, error) {
		return caller.CallTool(ctx, tool, map[string]any{"size": size})
	}
	out, err := call("structured", MaxToolResultBytes)
	require.NoError(t, err, "a result at the limit, though its text doubles it past the frame")
	assert.Len(t, out["v"], MaxToolResultBytes-len(`{"v":""}`))

	for _, tc := range []struct {
		tool string
		size int
	}{
		{"structured", MaxToolResultBytes + 1},
		{"structured", mcp.DefaultMaxLineLength + 1},
		{"text", MaxToolResultBytes + 1},
		{"text", mcp.DefaultMaxLineLength + 1},
	} {
		_, err := call(tc.tool, tc.size)
		var refusal *RefusalError
		require.ErrorAs(t, err, &refusal, tc)
		assert.Equal(t, CodeResultTooLarge, refusal.Code)
		assert.Contains(t, refusal.Text, "8388608 bytes one tool result may hand a script")
		assert.Contains(t, refusal.Text, "a smaller page")
		assert.NotContains(t, refusal.Text, "xxxx", "no part of the result is in the error")
		assert.GreaterOrEqual(t, refusal.Envelope["result_bytes"], float64(tc.size))
		assert.EqualValues(t, MaxToolResultBytes, refusal.Envelope["tool_result_max_bytes"])

		next, err := call("structured", 100)
		require.NoError(t, err, "the run goes on")
		assert.Len(t, next["v"], 100-len(`{"v":""}`))
	}
}

// A resource past the frame fails its read and leaves the session open.
func TestReadResource_PastTheFrameKeepsTheSession(t *testing.T) {
	ctx := context.Background()
	caller := sizedServer(t)
	_, err := caller.CallTool(ctx, ResourceRead, map[string]any{"resource": "mcp://user/jane/big.txt"})
	require.Error(t, err)
	assert.Less(t, len(err.Error()), 1000)
	_, err = caller.CallTool(ctx, "structured", map[string]any{"size": 100})
	require.NoError(t, err)
}

// bounded keeps every field of a result it slims, and a failure's text.
func TestLimitedConn_Bounded(t *testing.T) {
	c := &limitedConn{maxResult: 40, maxFrame: 400}
	answer := func(result string) map[string]any {
		t.Helper()
		resp := c.bounded(&jsonrpc.Response{Result: json.RawMessage(result)})
		require.NoError(t, resp.Error)
		var out map[string]any
		require.NoError(t, json.Unmarshal(resp.Result, &out))
		return out
	}
	got := answer(`{"content":[{"type":"text","text":"a"}],"structuredContent":{"n":1},"_meta":{"k":"v"},"resultType":"complete"}`)
	assert.Equal(t, map[string]any{
		"content": []any{}, "structuredContent": map[string]any{"n": 1.0}, "_meta": map[string]any{"k": "v"}, "resultType": "complete",
	}, got)
	got = answer(`{"content":[{"type":"text","text":"no"}],"structuredContent":null}`)
	assert.Len(t, got["content"], 1, "a null structured result is none")
	got = answer(`{"content":[{"type":"text","text":"why it failed"}],"structuredContent":{"error":{}},"isError":true}`)
	assert.Len(t, got["content"], 1, "a failure's text is what the run's error says")
	got = answer(`{"content":[],"structuredContent":{},"_meta":"` + strings.Repeat("m", 500) + `"}`)
	assert.Equal(t, true, got["isError"], "what is around the result cannot pass the frame either")

	other := &jsonrpc.Response{Result: json.RawMessage(`{"tools":"` + strings.Repeat("t", 100) + `"}`)}
	assert.Same(t, other, c.bounded(other), "an answer that is not a tool result is left alone")
	big := c.bounded(&jsonrpc.Response{Result: json.RawMessage(`{"tools":"` + strings.Repeat("t", 500) + `"}`)})
	require.ErrorContains(t, big.Error, frameTooLarge)
}

// TestAppDBLimits lists the ceilings of the connections the caller reaches.
func TestAppDBLimits(t *testing.T) {
	ctx := context.Background()
	installed.Store(nil)
	assert.Equal(t, []ConnectionLimits{}, AppDBLimits(ctx), "no application database on the deployment")
	install(t, &fakeAppDB{}, nil)
	assert.Equal(t, []ConnectionLimits{}, AppDBLimits(ctx), "a runner that lists none")

	limits := toolkit.StatementLimits{TimeoutSeconds: 30, TimeoutSource: "default", MaxRows: 1000, MaxRowsSource: "default"}
	db := &listedAppDB{conns: []toolkit.ConnectionDetail{
		{Name: "orders", Statement: &limits}, {Name: "payroll", Statement: &limits}, {Name: "other"},
	}}
	install(t, db, func(_ context.Context, connection string) error {
		if connection == "payroll" {
			return errors.New("not yours")
		}
		return nil
	})
	got, err := json.Marshal(AppDBLimits(ctx))
	require.NoError(t, err)
	assert.JSONEq(t, `[{"connection":"orders","statement_timeout_seconds":30,"statement_timeout_source":"default","max_rows":1000,"max_rows_source":"default"}]`, string(got))
}

// listedAppDB is an application database runner that lists its connections.
type listedAppDB struct {
	fakeAppDB
	conns []toolkit.ConnectionDetail
}

func (l *listedAppDB) ListConnections() []toolkit.ConnectionDetail { return l.conns }

// TestAppDBCaller_SaysWhatCappedAStatement is #3165: the answer and the
// failure carry the ceiling, and a statement nothing capped does not.
func TestAppDBCaller_SaysWhatCappedAStatement(t *testing.T) {
	ctx := context.Background()
	db := &fakeAppDB{result: &postgres.Result{Connection: "shop", Command: "UPDATE", RowsAffected: 3, TimeoutCappedBy: 30}}
	install(t, db, nil)
	args := map[string]any{"connection": "shop", "sql": "UPDATE a SET b = 1", "timeout_seconds": 600}
	out, err := newAppDBCaller(ctx).call(ctx, AppDBExecute, args)
	require.NoError(t, err)
	assert.Equal(t, 30, out[TimeoutCappedBy])
	assert.Equal(t, 600, db.got[0].TimeoutSeconds)

	db.result.TimeoutCappedBy = 0
	out, err = newAppDBCaller(ctx).call(ctx, AppDBExecute, args)
	require.NoError(t, err)
	assert.NotContains(t, out, TimeoutCappedBy)

	db.err = &postgres.FailedError{
		Code: postgres.CodeStatementFailed, Summary: "SQLSTATE 57014 (query_canceled)",
		Statement:       &postgres.StatementError{SQLState: "57014", Message: "canceling statement due to statement timeout"},
		TimeoutCappedBy: 30, Stopped: "Stopped at 30 seconds.",
	}
	_, err = newAppDBCaller(ctx).call(ctx, AppDBExecute, args)
	var refusal *RefusalError
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, 30, refusal.Envelope[TimeoutCappedBy])
	assert.Contains(t, refusal.Text, "Stopped at 30 seconds.")
}

// downTransport connects to nothing.
type downTransport struct{ err error }

func (d downTransport) Connect(context.Context) (mcp.Connection, error) { return nil, d.err }

func TestLimitedTransport_ConnectFails(t *testing.T) {
	down := errors.New("no session")
	conn, err := (&limitedTransport{Transport: downTransport{down}}).Connect(t.Context())
	require.ErrorIs(t, err, down)
	assert.Nil(t, conn)
}
