package toolrun

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// approvals is a server whose approval tool files what it is asked, or not.
func approvals(t *testing.T, answer *mcp.CallToolResult) (caller *mcp.ClientSession, filed map[string]any) {
	t.Helper()
	asked := map[string]any{}
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "v1"}, nil)
	if answer != nil {
		server.AddTool(&mcp.Tool{Name: "manage_approval", InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return answer, json.Unmarshal(r.Params.Arguments, &asked)
			})
	}
	session, done, err := Open(t.Context(), server)
	require.NoError(t, err)
	t.Cleanup(done)
	return session, asked
}

func text(s ...string) []mcp.Content {
	out := make([]mcp.Content, 0, len(s))
	for _, one := range s {
		out = append(out, &mcp.TextContent{Text: one})
	}
	return out
}

func TestAskApproval(t *testing.T) {
	session, asked := approvals(t, &mcp.CallToolResult{Content: text("filed", `{"id":"ap_7"}`)})
	assert.Equal(t, "ap_7", AskApproval(t.Context(), session, "api_invoke_endpoint", map[string]any{"path": "/refunds"}, "a refund"))
	assert.Equal(t, map[string]any{
		"command": "submit", "kind": "call", "tool": "api_invoke_endpoint", "calls": float64(1), "reason": "a refund",
		"arguments": map[string]any{"path": "/refunds"},
	}, asked, "the request holds the very call that waits")

	session, _ = approvals(t, &mcp.CallToolResult{IsError: true, Content: text(`{"id":"ap_8"}`)})
	assert.Empty(t, AskApproval(t.Context(), session, "t", nil, ""), "a refusal filed nothing")
	session, _ = approvals(t, &mcp.CallToolResult{Content: text("ok")})
	assert.Empty(t, AskApproval(t.Context(), session, "t", nil, ""))
	session, _ = approvals(t, nil)
	assert.Empty(t, AskApproval(t.Context(), session, "t", nil, ""), "a server without approvals")
}

func TestOpen_ClosesBothEnds(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "v1"}, nil)
	session, done, err := Open(t.Context(), server)
	require.NoError(t, err)
	_, err = session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	done()
	_, err = session.ListTools(t.Context(), nil)
	require.Error(t, err)
	for range server.Sessions() {
		t.Error("the server still holds the run")
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err = Open(ended, server)
	assert.Error(t, err, "a request that has ended runs nothing")
}
