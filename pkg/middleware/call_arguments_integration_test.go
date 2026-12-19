package middleware_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

const personal = "ZZ-personal-data-ZZ"

// translateGateway serves "translate", which does not keep what callers send,
// and "crm", which does.
type translateGateway struct{}

func (translateGateway) CallTarget(_ context.Context, a callargs.Address) callargs.Target {
	return callargs.Target{
		Served: true, Keeps: a.Connection == "crm",
		OperationID: "translateText", Method: "POST", Template: "/v1/projects/{project}/translate",
	}
}

// callArgumentsSession is a client of a real server with the layers that
// record a call, in production order, over an api_invoke_endpoint that answers
// as handler does.
func callArgumentsSession(t *testing.T, handler mcp.ToolHandler) (*mcp.ClientSession, *testAuditStore, func() string) {
	t.Helper()
	tr, spans := recorderTracer(t)
	store := &testAuditStore{}
	server := mcp.NewServer(&mcp.Implementation{Name: "test-platform", Version: "v0.0.1"}, nil)
	server.AddTool(&mcp.Tool{Name: "api_invoke_endpoint", InputSchema: json.RawMessage(`{"type":"object"}`)}, handler)
	server.AddReceivingMiddleware(middleware.MCPErrorContractMiddleware())
	server.AddReceivingMiddleware(middleware.MCPToolCallMiddleware(
		okAuth(), &testAuthorizer{persona: "analyst"},
		&testToolkitLookup{tools: map[string]struct{ kind, name, conn string }{"api_invoke_endpoint": {kind: "api", name: "api", conn: "translate"}}},
		middleware.ToolCallConfig{Transport: "stdio", AdminPersona: "admin"},
	))
	server.AddReceivingMiddleware(middleware.MCPAuditMiddleware(store))
	server.AddReceivingMiddleware(middleware.MCPTracingMiddleware(tr))
	server.AddReceivingMiddleware(callargs.Middleware(callargs.New(func() []callargs.Gateway { return []callargs.Gateway{translateGateway{}} })))
	session, err := connectClientServer(context.Background(), server)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session, store, func() string {
		var b bytes.Buffer
		for _, s := range spans.Ended() {
			_, _ = b.WriteString(s.Name() + s.Status().Description)
			for _, a := range s.Attributes() {
				_, _ = b.WriteString(" " + a.Value.String())
			}
			for _, e := range s.Events() {
				for _, a := range e.Attributes {
					_, _ = b.WriteString(" " + a.Value.String())
				}
			}
		}
		return b.String()
	}
}

// translateArgs is a call sending personal in every place a caller can.
func translateArgs(connection string, body any) map[string]any {
	return map[string]any{
		"connection": connection, "operation_id": "translateText", "path_params": map[string]any{"project": personal},
		"query_params": map[string]any{"q": personal}, "headers": map[string]any{"X-Ref": personal}, "body": body,
	}
}

// TestIntegration_CallArgumentsNotKept holds #3183 for the audit row and the
// span of a call through the real server: the row says what was called and by
// whom and not what was sent, for a success, an upstream failure that repeats
// the body, an error and a panic.
func TestIntegration_CallArgumentsNotKept(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	answers := map[string]mcp.ToolHandler{
		"": func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Hola"}}}, nil
		},
		"The upstream answered 400. Its message is not kept, because it can repeat what was sent.": func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{
				IsError: true, Meta: mcp.Meta{callargs.MetaStatus: 400},
				Content: []mcp.Content{&mcp.TextContent{Text: "invalid text: " + personal}},
			}, nil
		},
		"The upstream answered 422. Its message is not kept, because it can repeat what was sent.": func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			// The gateway proxied the refusal, so the result is no tool error.
			return &mcp.CallToolResult{
				Meta: mcp.Meta{
					callargs.MetaStatus: 422, observability.MetaAuditOutcome: observability.OutcomeUpstream4xx,
					observability.MetaAuditOutcomeMessage: personal,
				},
				Content: []mcp.Content{&mcp.TextContent{Text: "invalid text: " + personal}},
			}, nil
		},
		"The call failed. Its message is not kept, because it can repeat what was sent.": func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return nil, errors.New("sending " + personal)
		},
		"panic": func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) { panic(personal) },
	}
	for want, handler := range answers {
		t.Run(want, func(t *testing.T) {
			for form, body := range map[string]any{"object": map[string]any{"text": personal}, "string of JSON": `{"text":"` + personal + `"}`} {
				session, store, spans := callArgumentsSession(t, handler)
				res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "api_invoke_endpoint", Arguments: translateArgs("translate", body)})
				if want != "" && want != "panic" {
					answered, _ := json.Marshal(res)
					if err != nil {
						answered = []byte(err.Error())
					}
					assert.Contains(t, string(answered), personal, "the caller keeps the whole answer")
				}
				require.Eventually(t, func() bool { return len(store.Events()) == 1 }, 5*time.Second, 5*time.Millisecond)
				ev := store.Events()[0]
				raw, merr := json.Marshal(ev)
				require.NoError(t, merr)
				assert.NotContains(t, string(raw), personal, form)
				assert.NotContains(t, spans(), personal, form)
				assert.True(t, ev.ArgumentsNotKept)
				assert.Equal(t, "u@example.com", ev.UserEmail)
				assert.Equal(t, want == "", ev.Success)
				if want != "panic" {
					assert.Equal(t, want, ev.ErrorMessage)
				}
				assert.Equal(t, map[string]any{
					"connection": "translate", "operation_id": "translateText", "method": "POST", "path": "/v1/projects/{project}/translate",
					"path_params": "[REDACTED]", "query_params": "[REDACTED]", "headers": "[REDACTED]", "body": "[REDACTED]",
				}, ev.Parameters)
			}
		})
	}
	assert.NotContains(t, logged.String(), personal, "the server log")

	session, store, _ := callArgumentsSession(t, answers[""])
	_, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "api_invoke_endpoint", Arguments: translateArgs("crm", map[string]any{"text": personal})})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(store.Events()) == 1 }, 5*time.Second, 5*time.Millisecond)
	ev := store.Events()[0]
	assert.False(t, ev.ArgumentsNotKept)
	assert.Equal(t, map[string]any{"text": personal}, ev.Parameters["body"], "a connection left as it was is recorded as it was")
}
