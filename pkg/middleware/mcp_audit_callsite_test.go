package middleware_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// auditCallSite makes one tool call carrying a call site in its _meta over a
// real server with the tool-call and audit middleware, connected under ctx,
// and returns the call site the audit event recorded.
func auditCallSite(ctx context.Context, t *testing.T, meta mcp.Meta) []string {
	t.Helper()
	store := &testAuditStore{}
	server := mcp.NewServer(&mcp.Implementation{Name: "test-platform", Version: "v0.0.1"}, nil)
	server.AddTool(&mcp.Tool{
		Name: chainTestTrinoQuery, InputSchema: json.RawMessage(`{"type":"object"}`),
	}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	})
	server.AddReceivingMiddleware(middleware.MCPAuditMiddleware(store))
	server.AddReceivingMiddleware(middleware.MCPToolCallMiddleware(
		&testAuthenticator{userInfo: &middleware.UserInfo{UserID: "script:nightly", Roles: []string{chainTestAnalyst}}},
		&testAuthorizer{persona: "data-analyst"},
		&testToolkitLookup{tools: map[string]struct{ kind, name, conn string }{
			chainTestTrinoQuery: {kind: chainTestTrino, name: chainTestProduction, conn: chainTestProdTrino},
		}},
		middleware.ToolCallConfig{Transport: chainTestStdio, AdminPersona: "admin"},
	))
	session, err := connectClientServer(ctx, server)
	require.NoError(t, err)
	defer func() { _ = session.Close() }()

	params := &mcp.CallToolParams{Name: chainTestTrinoQuery, Arguments: map[string]any{}}
	params.Meta = meta
	_, err = session.CallTool(context.Background(), params)
	require.NoError(t, err)
	return waitForAuditEvents(t, store)[0].CallSite
}

// A script's call records where in the script it was made (#1907), sent in the
// request's _meta, so a run's calls are drawn on the Flow card that made them.
func TestMiddlewareChain_AScriptCallRecordsItsCallSite(t *testing.T) {
	ctx := middleware.WithSource(context.Background(), middleware.SourceScript)
	site := []string{"40:5", "31:20"}
	assert.Equal(t, site, auditCallSite(ctx, t, mcp.Meta{scriptcallsite.MetaKey: site}))
	assert.Nil(t, auditCallSite(ctx, t, nil), "a call that sends none records none")
	assert.Nil(t, auditCallSite(ctx, t, mcp.Meta{scriptcallsite.MetaKey: []string{"not a site"}}),
		"a malformed site is not recorded")
}

// Only a script's own calls carry one: any other caller's _meta says nothing
// the platform recorded.
func TestMiddlewareChain_AnotherCallersCallSiteIsIgnored(t *testing.T) {
	assert.Nil(t, auditCallSite(context.Background(), t, mcp.Meta{scriptcallsite.MetaKey: []string{"1:1"}}))
}

// TestMiddlewareChain_TheFeedbackPromptReachesTheAuditRow is #2885 through the
// assembled chain: a refusal naming arguments the tool does not take reaches
// the client with the reporting sentence, and the audit event records which
// prompt it carried; a persona that may not post gets neither.
func TestMiddlewareChain_TheFeedbackPromptReachesTheAuditRow(t *testing.T) {
	feedbackprompt.SetGate(func(_ context.Context, persona string) bool { return persona == "data-analyst" })
	t.Cleanup(func() { feedbackprompt.SetGate(nil) })
	for _, tc := range []struct {
		persona, label string
		told           bool
	}{
		{"data-analyst", feedbackprompt.LabelMissing, true},
		{"viewer", "", false},
	} {
		store := &testAuditStore{}
		server := mcp.NewServer(&mcp.Implementation{Name: "test-platform", Version: "v0.0.1"}, nil)
		server.AddTool(&mcp.Tool{
			Name: chainTestTrinoQuery, InputSchema: json.RawMessage(`{"type":"object"}`),
		}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return middleware.BuildErrorResult(middleware.ClientInputError("invalid_arguments", "unknown parameter hue", "h")), nil
		})
		server.AddReceivingMiddleware(feedbackprompt.Middleware(feedbackprompt.Options{
			Session: func(context.Context) string { return "dps_chain_" + tc.persona },
		}))
		server.AddReceivingMiddleware(middleware.MCPAuditMiddleware(store))
		server.AddReceivingMiddleware(middleware.MCPToolCallMiddleware(
			&testAuthenticator{userInfo: &middleware.UserInfo{UserID: "u1", Roles: []string{chainTestAnalyst}}},
			&testAuthorizer{persona: tc.persona},
			&testToolkitLookup{tools: map[string]struct{ kind, name, conn string }{
				chainTestTrinoQuery: {kind: chainTestTrino, name: chainTestProduction, conn: chainTestProdTrino},
			}},
			middleware.ToolCallConfig{Transport: chainTestStdio, AdminPersona: "admin"},
		))
		session, err := connectClientServer(context.Background(), server)
		require.NoError(t, err)
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: chainTestTrinoQuery, Arguments: map[string]any{"hue": "x"}})
		require.NoError(t, err)
		_ = session.Close()
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				_, _ = b.WriteString(tc.Text)
			}
		}
		text := b.String()
		assert.Equal(t, tc.told, strings.Contains(text, "topic=platform"), "%s: %q", tc.persona, text)
		assert.Equal(t, tc.label, waitForAuditEvents(t, store)[0].FeedbackPrompt, tc.persona)
	}
}
