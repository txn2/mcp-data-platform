package callargs

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// secret is a value a caller sends that must be in nothing that is kept.
const secret = "ZZ-personal-data-ZZ"

// gateway serves two connections: "translate", which does not keep what
// callers send, and "crm", which does.
type gateway struct{}

func (gateway) CallTarget(_ context.Context, a Address) Target {
	switch a.Connection {
	case "crm":
		return Target{Served: true, Keeps: true}
	case "translate":
		t := Target{Served: true, Method: a.Method}
		if a.OperationID == "translateText" || a.Path == "/v1/projects/"+secret+"/translate?q="+secret {
			t.OperationID, t.Method, t.Template = "translateText", "POST", "/v1/projects/{project}/translate"
		}
		return t
	}
	return Target{}
}

type registry []any

func (r registry) All() []any { return r }

func policy() Policy { return Among(registry{"not a gateway", gateway{}}) }

func noSecret(t *testing.T, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), secret)
}

func TestPolicyKeepsTheOperationAndNoValue(t *testing.T) {
	cases := map[string]struct {
		tool string
		args map[string]any
		want map[string]any
		op   string
	}{
		"operation id with a body object": {
			tool: toolInvoke,
			args: map[string]any{
				"connection": "translate", "operation_id": "translateText", "path_params": map[string]any{"project": secret},
				"query_params": map[string]any{"q": secret}, "headers": map[string]any{"X-Ref": secret},
				"body": map[string]any{"text": secret}, "timeout_seconds": float64(5), "purpose": secret, "select": secret,
			},
			want: map[string]any{
				"connection": "translate", "operation_id": "translateText", "method": "POST", "path": "/v1/projects/{project}/translate",
				"path_params": Marker, "query_params": Marker, "headers": Marker, "body": Marker, "select": Marker, "timeout_seconds": float64(5),
			},
			op: "translateText",
		},
		"method and path with a query and a body string": {
			tool: toolInvoke,
			args: map[string]any{
				"connection": "translate", "method": "POST", "path": "/v1/projects/" + secret + "/translate?q=" + secret,
				"body": `{"text":"` + secret + `"}`, secret: "an argument nobody knows",
			},
			want: map[string]any{
				"connection": "translate", "operation_id": "translateText", "method": "POST", "path": "/v1/projects/{project}/translate",
				"query_params": Marker, "body": Marker,
			},
			op: "translateText",
		},
		"a stored file as the body": {
			tool: toolInvoke,
			args: map[string]any{"connection": "translate", "method": "PUT", "path": "/people/" + secret, "body_ref": "mcp:resource:" + secret},
			want: map[string]any{"connection": "translate", "method": "PUT", "path": Marker, "body_ref": Marker},
			op:   "PUT",
		},
		"a path nothing matches is its method alone": {
			tool: toolInvoke,
			args: map[string]any{"connection": "translate", "method": "PUT", "path": "/people/" + secret, "body": []any{secret}},
			want: map[string]any{"connection": "translate", "method": "PUT", "path": Marker, "body": Marker},
			op:   "PUT",
		},
		"an operation the catalog does not declare": {
			tool: toolInvoke,
			args: map[string]any{"connection": "translate", "operation_id": secret, "spec": secret, "body": map[string]any{}},
			want: map[string]any{"connection": "translate", "operation_id": Marker, "spec": Marker},
		},
		"an export keeps what it writes": {
			tool: toolExport,
			args: map[string]any{
				"connection": "translate", "operation_id": "translateText", "name": "Notice", "tags": []any{"a"},
				"body": secret, "expect_rows": secret,
			},
			want: map[string]any{
				"connection": "translate", "operation_id": "translateText", "method": "POST", "path": "/v1/projects/{project}/translate",
				"name": "Notice", "tags": []any{"a"}, "body": Marker, "expect_rows": Marker,
			},
			op: "translateText",
		},
		"a connection nobody serves": {
			tool: toolInvoke,
			args: map[string]any{"connection": "gone", "method": "GET", "path": "/" + secret},
			want: map[string]any{"connection": "gone", "method": Marker, "path": Marker},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := policy().Of(context.Background(), tc.tool, tc.args)
			require.NotNil(t, got)
			assert.Equal(t, tc.want, got.Args)
			assert.Equal(t, tc.want, got.Row)
			assert.Equal(t, tc.op, got.Operation)
			noSecret(t, got)
		})
	}
}

func TestPolicyKeepsWhatItShould(t *testing.T) {
	ctx := context.Background()
	args := map[string]any{"connection": "crm", "method": "GET", "path": "/people"}
	assert.Nil(t, policy().Of(ctx, toolInvoke, args), "the connection keeps its call arguments")
	assert.Nil(t, policy().Of(ctx, "trino_query", map[string]any{"connection": "translate", "sql": "SELECT 1"}), "no API call")
	assert.Nil(t, policy().Of(ctx, toolInvoke, nil), "a call that sent nothing has nothing to withhold")
	assert.Nil(t, policy().Of(ctx, "manage_approval", map[string]any{"command": "submit", "tool": toolInvoke}), "no call named")
	assert.Nil(t, policy().Of(ctx, "manage_script", map[string]any{"connection": "crm", "tool": toolInvoke, "arguments": map[string]any{"method": "GET"}}),
		"the connection is named beside the call")
}

// A deployment that cannot read a connection's setting keeps nothing.
func TestNoGatewayKeepsNothing(t *testing.T) {
	args := map[string]any{"connection": "crm", "method": "GET", "path": "/people/" + secret}
	for name, p := range map[string]Policy{"nil policy": nil, "no registry": Among[any](registry(nil)), "nil registry": Among[any, interface{ All() []any }](nil)} {
		t.Run(name, func(t *testing.T) {
			got := p.Of(context.Background(), toolInvoke, args)
			require.NotNil(t, got)
			noSecret(t, got)
		})
	}
}

// A tool that carries an API call in its arguments keeps its own and withholds
// the call's, whichever form they arrive in.
func TestPolicyReadsACallCarriedByAnotherTool(t *testing.T) {
	call := map[string]any{"connection": "translate", "operation_id": "translateText", "body": secret}
	text, err := json.Marshal(call)
	require.NoError(t, err)
	for name, arguments := range map[string]any{"object": call, "string of JSON": string(text), "not JSON": secret} {
		t.Run(name, func(t *testing.T) {
			got := policy().Of(context.Background(), "manage_approval", map[string]any{
				"command": "submit", "tool": toolInvoke, "arguments": arguments, "reason": "The notice is due.", "result": secret,
			})
			require.NotNil(t, got)
			assert.Equal(t, "The notice is due.", got.Row["reason"])
			assert.Equal(t, got.Args, got.Row["arguments"])
			noSecret(t, got)
		})
	}
}

func TestSetting(t *testing.T) {
	for _, tc := range []struct {
		value any
		keeps bool
	}{{nil, true}, {true, true}, {"true", true}, {false, false}, {"false", false}, {"off", false}, {float64(1), false}} {
		assert.Equal(t, tc.keeps, Keeps(map[string]any{ConfigKey: tc.value}), "%v", tc.value)
	}
	assert.True(t, Keeps(nil), "on by default")

	saved := map[string]any{"base_url": "https://api.example.com"}
	Carry(map[string]any{ConfigKey: false}, saved)
	assert.False(t, Keeps(saved), "a save that does not name the setting leaves it off")
	saved = map[string]any{ConfigKey: true}
	Carry(map[string]any{ConfigKey: false}, saved)
	assert.True(t, Keeps(saved), "saying true turns it on")
	saved = map[string]any{}
	Carry(map[string]any{}, saved)
	assert.NotContains(t, saved, ConfigKey)
}

func TestAnswerKeepsASuccessWithoutTheRequestAndAFailuresStatusAlone(t *testing.T) {
	c := &Call{Connection: "translate"}
	assert.Nil(t, c.Answer(nil))
	ok := c.Answer(map[string]any{"status": float64(200), "body": "Hola", "resolved_path": secret, "next_arguments": map[string]any{"path": secret}})
	assert.Equal(t, map[string]any{"status": float64(200), "body": "Hola"}, ok)
	refused := c.Answer(map[string]any{"status": float64(400), "body": secret, "duration_ms": float64(3), "error": secret})
	assert.Equal(t, map[string]any{
		"status": float64(400), "duration_ms": float64(3),
		"error": "The upstream answered 400. Its message is not kept, because it can repeat what was sent.",
	}, refused)
	assert.Equal(t, "The call failed. Its message is not kept, because it can repeat what was sent.", c.Failure(0))
	assert.Equal(t, 503, Status(map[string]any{"upstream_status": 503, "status": float64(200)}))
	assert.Equal(t, 201, Status(map[string]any{"status": int64(201)}))
	assert.Zero(t, Status(map[string]any{"status": "done"}))
}

func TestMatchesByOperation(t *testing.T) {
	kept := map[string]any{"connection": "translate", "operation_id": "translateText", "method": "POST", "path": "/v1/projects/{project}/translate"}
	unmatched := map[string]any{"connection": "translate", "method": "POST", "path": Marker}
	unknownOp := map[string]any{"connection": "translate", "operation_id": Marker}
	for _, tc := range []struct {
		name string
		kept map[string]any
		args map[string]any
		want bool
	}{
		{"the operation id", kept, map[string]any{"connection": "translate", "operation_id": "translateText"}, true},
		{"another operation id", kept, map[string]any{"connection": "translate", "operation_id": "detect"}, false},
		{"another connection", kept, map[string]any{"connection": "crm", "operation_id": "translateText"}, false},
		{"method and path", kept, map[string]any{"connection": "translate", "method": "post", "path": "/v1/projects/p1/translate?x=1"}, true},
		{"a full address", kept, map[string]any{"connection": "translate", "method": "POST", "path": "https://api.example.com/v1/projects/p1/translate"}, true},
		{"another path", kept, map[string]any{"connection": "translate", "method": "POST", "path": "/v1/detect"}, false},
		{"another method", kept, map[string]any{"connection": "translate", "method": "GET", "path": "/v1/projects/p1/translate"}, false},
		{"a path not kept matches by method", unmatched, map[string]any{"connection": "translate", "method": "POST", "path": "/any"}, true},
		{"an operation id not kept", unknownOp, map[string]any{"connection": "translate", "operation_id": "mine"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) { assert.Equal(t, tc.want, Matches(tc.kept, tc.args)) })
	}
}

func TestPathNamesTheTemplate(t *testing.T) {
	ctx := context.Background()
	assert.Equal(t, "/people/7", Path(ctx, "/people/7"), "a call whose arguments are kept")
	assert.Equal(t, "/people/{id}", Path(With(ctx, &Call{Args: map[string]any{"path": "/people/{id}"}}), "/people/7"))
	assert.Equal(t, Marker, Path(With(ctx, &Call{}), "/people/7"))
}

// callTool sends one tools/call through the middleware to a handler.
func callTool(ctx context.Context, t *testing.T, tool, arguments string, next mcp.MethodHandler) (mcp.Result, error) {
	t.Helper()
	req := &mcp.ServerRequest[*mcp.CallToolParamsRaw]{Params: &mcp.CallToolParamsRaw{Name: tool, Arguments: json.RawMessage(arguments)}}
	return Middleware(policy())(next)(ctx, methodToolsCall, req)
}

func TestMiddlewareMarksTheCallAndStampsAFailure(t *testing.T) {
	ctx := context.Background()
	failed := func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		require.NotNil(t, From(ctx))
		return &mcp.CallToolResult{
			IsError: true, Meta: mcp.Meta{MetaStatus: 422},
			Content: []mcp.Content{&mcp.TextContent{Text: "you sent " + secret}},
		}, nil
	}
	res, err := callTool(ctx, t, toolInvoke, `{"connection":"translate","operation_id":"translateText","body":"x"}`, failed)
	require.NoError(t, err)
	ctr, ok := res.(*mcp.CallToolResult)
	require.True(t, ok)
	assert.Equal(t, "The upstream answered 422. Its message is not kept, because it can repeat what was sent.", ctr.Meta[MetaFailure])
	text, ok := ctr.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	assert.Contains(t, text.Text, secret, "the caller keeps the whole answer")

	// A protocol error carries the sentence in its data, its own code and data kept.
	_, err = callTool(ctx, t, toolInvoke, `{"connection":"translate"}`, func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "bad " + secret, Data: json.RawMessage(`{"field":"body"}`)}
	})
	var wire *jsonrpc.Error
	require.ErrorAs(t, err, &wire)
	assert.Equal(t, int64(jsonrpc.CodeInvalidParams), wire.Code)
	assert.Contains(t, string(wire.Data), `"field":"body"`)
	assert.Equal(t, "The call failed. Its message is not kept, because it can repeat what was sent.", StoredFailure(err))
	_, err = callTool(ctx, t, toolInvoke, `{"connection":"translate"}`, func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return nil, errors.New("plain " + secret)
	})
	assert.NotEmpty(t, StoredFailure(err))
	assert.Empty(t, StoredFailure(errors.New("plain")))
	assert.Empty(t, StoredFailure(&jsonrpc.Error{Data: json.RawMessage(`[1]`)}))
}

func TestMiddlewareLeavesOtherCallsUnmarked(t *testing.T) {
	plain := errors.New("the tool's own error")
	unmarked := func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		assert.Nil(t, From(ctx))
		return &mcp.CallToolResult{}, plain
	}
	ctx := context.Background()
	for name, c := range map[string][2]string{
		"a connection that keeps them": {toolInvoke, `{"connection":"crm","method":"GET","path":"/"}`},
		"no arguments":                 {toolInvoke, ``},
		"another tool's unreadable":    {"trino_query", `[`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := callTool(ctx, t, c[0], c[1], unmarked)
			require.Equal(t, plain, err, "its error is its own")
		})
	}
	// A call a handler's script makes while it decides a marked one is its own.
	_, err := callTool(With(ctx, &Call{}), t, "trino_query", `{"sql":"SELECT 1"}`, unmarked)
	require.Equal(t, plain, err)
	_, err = Middleware(policy())(unmarked)(ctx, "tools/list", nil)
	require.Equal(t, plain, err)

	// An API call whose arguments do not read keeps none of them.
	_, err = callTool(ctx, t, toolInvoke, `"`+secret+`"`, func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		require.NotNil(t, From(ctx))
		noSecret(t, From(ctx))
		return &mcp.CallToolResult{}, nil
	})
	require.NoError(t, err)
}

func TestUpstreamStatus(t *testing.T) {
	assert.Zero(t, UpstreamStatus(nil))
	assert.Zero(t, UpstreamStatus(&mcp.CallToolResult{}))
	assert.Equal(t, 500, UpstreamStatus(&mcp.CallToolResult{Meta: mcp.Meta{MetaStatus: float64(500)}}))
}

// A tool naming the connection beside the call it carries is decided by that
// connection, and the call's own arguments are still read for its operation.
func TestPolicyACallCarriedBesideItsConnection(t *testing.T) {
	carrying := func(call any) *Call {
		return policy().Of(t.Context(), "manage_script", map[string]any{
			"action": "handler_test", "tool": toolInvoke, "connection": "translate", "arguments": call,
		})
	}
	for _, call := range []any{
		map[string]any{"operation_id": "translateText", "body": secret},
		`{"operation_id": "translateText", "body": "` + secret + `"}`,
	} {
		got := carrying(call)
		require.NotNil(t, got)
		assert.Equal(t, "translateText", got.Operation)
		assert.Equal(t, Marker, got.Args["body"])
		noSecret(t, got)
	}
	got := carrying(secret)
	require.NotNil(t, got, "arguments that are no object are not kept")
	assert.Equal(t, map[string]any{"connection": "translate"}, got.Args)
	noSecret(t, got)
}

// An argument holding nothing is left out of what is kept, whatever its type.
func TestPolicyLeavesOutWhatWasNotSent(t *testing.T) {
	got := policy().Of(t.Context(), toolInvoke, map[string]any{
		"connection": "translate", "method": "PUT", "body": []any{}, "headers": map[string]any{}, "select": "", "query_params": nil,
	})
	require.NotNil(t, got)
	assert.Equal(t, map[string]any{"connection": "translate", "method": "PUT"}, got.Args)
}
