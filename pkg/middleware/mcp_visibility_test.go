package middleware

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsToolVisible(t *testing.T) {
	tests := []struct {
		name    string
		tool    string
		allow   []string
		deny    []string
		visible bool
	}{
		{
			name:    "no rules - all visible",
			tool:    testAuditToolName,
			visible: true,
		},
		{
			name:    "allow only - matching",
			tool:    testAuditToolName,
			allow:   []string{"trino_*"},
			visible: true,
		},
		{
			name:    "allow only - not matching",
			tool:    "graphql_discover",
			allow:   []string{"trino_*"},
			visible: false,
		},
		{
			name:    "deny only - matching",
			tool:    "graphql_delete",
			deny:    []string{"graphql_delete*"},
			visible: false,
		},
		{
			name:    "deny only - not matching",
			tool:    "s3_list",
			deny:    []string{"graphql_delete*"},
			visible: true,
		},
		{
			name:    "allow and deny - allowed then denied",
			tool:    "trino_delete_table",
			allow:   []string{"trino_*"},
			deny:    []string{"*_delete_*"},
			visible: false,
		},
		{
			name:    "allow and deny - allowed not denied",
			tool:    testAuditToolName,
			allow:   []string{"trino_*"},
			deny:    []string{"*_delete_*"},
			visible: true,
		},
		{
			name:    "allow and deny - not allowed",
			tool:    "graphql_discover",
			allow:   []string{"trino_*"},
			deny:    []string{"*_delete_*"},
			visible: false,
		},
		{
			name:    "exact match allow",
			tool:    "platform_info",
			allow:   []string{"platform_info"},
			visible: true,
		},
		{
			name:    "exact match deny",
			tool:    "platform_info",
			deny:    []string{"platform_info"},
			visible: false,
		},
		{
			name:    "multiple allow patterns",
			tool:    "graphql_discover",
			allow:   []string{"trino_*", "graphql_*"},
			visible: true,
		},
		{
			name:    "multiple deny patterns",
			tool:    "graphql_delete",
			deny:    []string{"trino_delete_*", "graphql_delete*"},
			visible: false,
		},
		{
			name:    "invalid allow pattern treated as non-match",
			tool:    testAuditToolName,
			allow:   []string{"[invalid"},
			visible: false,
		},
		{
			name:    "invalid deny pattern treated as non-match",
			tool:    testAuditToolName,
			deny:    []string{"[invalid"},
			visible: true,
		},
		{
			name:    "wildcard star matches all",
			tool:    "anything",
			allow:   []string{"*"},
			visible: true,
		},
		{
			name:    "empty allow empty deny slices",
			tool:    testAuditToolName,
			allow:   []string{},
			deny:    []string{},
			visible: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := IsToolVisible(tt.tool, tt.allow, tt.deny)
			if got != tt.visible {
				t.Errorf("IsToolVisible(%q, %v, %v) = %v, want %v",
					tt.tool, tt.allow, tt.deny, got, tt.visible)
			}
		})
	}
}

// asListToolsResult extracts a *mcp.ListToolsResult from a mcp.Result,
// failing the test if the type assertion fails.
func asListToolsResult(t *testing.T, result mcp.Result) *mcp.ListToolsResult {
	t.Helper()
	lr, ok := result.(*mcp.ListToolsResult)
	if !ok {
		t.Fatalf("expected *mcp.ListToolsResult, got %T", result)
	}
	return lr
}

func TestFilterToolVisibility(t *testing.T) {
	makeTools := func(names ...string) []*mcp.Tool {
		tools := make([]*mcp.Tool, len(names))
		for i, n := range names {
			tools[i] = &mcp.Tool{Name: n}
		}
		return tools
	}

	toolNames := func(tools []*mcp.Tool) []string {
		names := make([]string, len(tools))
		for i, tool := range tools {
			names[i] = tool.Name
		}
		return names
	}

	t.Run("non tools/list passthrough", func(t *testing.T) {
		result := &mcp.CallToolResult{}
		got, err := filterToolVisibility(context.Background(), ToolVisibilityConfig{GlobalAllow: []string{"trino_*"}}, "tools/call", result)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != result {
			t.Error("expected same result object for non-tools/list method")
		}
	})

	t.Run("nil result passthrough", func(t *testing.T) {
		got, err := filterToolVisibility(context.Background(), ToolVisibilityConfig{GlobalAllow: []string{"trino_*"}}, "tools/list", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != nil {
			t.Error("expected nil result to pass through")
		}
	})

	t.Run("non ListToolsResult type passthrough", func(t *testing.T) {
		result := &mcp.CallToolResult{}
		got, err := filterToolVisibility(context.Background(), ToolVisibilityConfig{GlobalAllow: []string{"trino_*"}}, "tools/list", result)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != result {
			t.Error("expected non-ListToolsResult to pass through")
		}
	})

	t.Run("empty tools list", func(t *testing.T) {
		result := &mcp.ListToolsResult{Tools: []*mcp.Tool{}}
		got, err := filterToolVisibility(context.Background(), ToolVisibilityConfig{GlobalAllow: []string{"trino_*"}}, "tools/list", result)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		listResult := asListToolsResult(t, got)
		if len(listResult.Tools) != 0 {
			t.Errorf("expected 0 tools, got %d", len(listResult.Tools))
		}
	})

	t.Run("allow filters correctly", func(t *testing.T) {
		result := &mcp.ListToolsResult{
			Tools: makeTools(testAuditToolName, "trino_describe_table", "graphql_discover", "s3_list"),
		}
		got, err := filterToolVisibility(context.Background(), ToolVisibilityConfig{GlobalAllow: []string{"trino_*"}}, "tools/list", result)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		listResult := asListToolsResult(t, got)
		names := toolNames(listResult.Tools)
		if len(names) != 2 {
			t.Fatalf("expected 2 tools, got %d: %v", len(names), names)
		}
		if names[0] != testAuditToolName || names[1] != "trino_describe_table" {
			t.Errorf("unexpected tools: %v", names)
		}
	})

	t.Run("deny filters correctly", func(t *testing.T) {
		result := &mcp.ListToolsResult{
			Tools: makeTools(testAuditToolName, "graphql_delete", "graphql_discover"),
		}
		got, err := filterToolVisibility(context.Background(), ToolVisibilityConfig{ResolveGlobalDeny: staticDeny("graphql_delete*")}, "tools/list", result)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		listResult := asListToolsResult(t, got)
		names := toolNames(listResult.Tools)
		if len(names) != 2 {
			t.Fatalf("expected 2 tools, got %d: %v", len(names), names)
		}
		if names[0] != testAuditToolName || names[1] != "graphql_discover" {
			t.Errorf("unexpected tools: %v", names)
		}
	})

	t.Run("allow and deny combined", func(t *testing.T) {
		result := &mcp.ListToolsResult{
			Tools: makeTools(testAuditToolName, "trino_delete_table", "graphql_discover", "s3_list"),
		}
		got, err := filterToolVisibility(context.Background(), ToolVisibilityConfig{GlobalAllow: []string{"trino_*"}, ResolveGlobalDeny: staticDeny("*_delete_*")}, "tools/list", result)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		listResult := asListToolsResult(t, got)
		names := toolNames(listResult.Tools)
		if len(names) != 1 {
			t.Fatalf("expected 1 tool, got %d: %v", len(names), names)
		}
		if names[0] != testAuditToolName {
			t.Errorf("expected trino_query, got %v", names)
		}
	})
}

func TestMCPToolVisibilityMiddleware(t *testing.T) {
	tools := []*mcp.Tool{
		{Name: testAuditToolName},
		{Name: "trino_describe_table"},
		{Name: "graphql_discover"},
		{Name: "s3_list"},
	}

	baseHandler := func(_ context.Context, method string, _ mcp.Request) (mcp.Result, error) {
		if method == "tools/list" {
			return &mcp.ListToolsResult{Tools: tools}, nil
		}
		return &mcp.CallToolResult{}, nil
	}

	mw := MCPToolVisibilityMiddleware(ToolVisibilityConfig{GlobalAllow: []string{"trino_*"}})
	handler := mw(baseHandler)

	t.Run("filters tools/list", func(t *testing.T) {
		result, err := handler(context.Background(), "tools/list", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		listResult := asListToolsResult(t, result)
		if len(listResult.Tools) != 2 {
			t.Errorf("expected 2 tools, got %d", len(listResult.Tools))
		}
	})

	t.Run("passes through non-tools/list", func(t *testing.T) {
		result, err := handler(context.Background(), "tools/call", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := result.(*mcp.CallToolResult); !ok {
			t.Error("expected CallToolResult for non-tools/list method")
		}
	})

	t.Run("propagates errors from next handler", func(t *testing.T) {
		errHandler := func(_ context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
			return nil, context.Canceled
		}
		errMW := MCPToolVisibilityMiddleware(ToolVisibilityConfig{GlobalAllow: []string{"trino_*"}})
		h := errMW(errHandler)
		_, err := h(context.Background(), "tools/list", nil)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled, got %v", err)
		}
	})
}

func TestFilterToolVisibility_PersonaFiltering(t *testing.T) {
	t.Run("persona denies tools not in allow list", func(t *testing.T) {
		result := &mcp.ListToolsResult{
			Tools: []*mcp.Tool{
				{Name: "trino_query"},
				{Name: "graphql_discover"},
				{Name: "s3_list"},
			},
		}

		cfg := ToolVisibilityConfig{
			Authenticator: &NoopAuthenticator{},
			IsToolAllowedForPersona: func(_ context.Context, _ []string, toolName string) bool {
				return toolName == "trino_query"
			},
		}

		ctx := WithPreAuthenticatedUser(context.Background(), &UserInfo{
			UserID: "test-user",
			Roles:  []string{"analyst"},
		})

		got, err := filterToolVisibility(ctx, cfg, "tools/list", result)
		require.NoError(t, err)
		listResult, ok := got.(*mcp.ListToolsResult)
		require.True(t, ok)
		assert.Len(t, listResult.Tools, 1)
		assert.Equal(t, "trino_query", listResult.Tools[0].Name)
	})

	t.Run("no persona filter passes all tools", func(t *testing.T) {
		result := &mcp.ListToolsResult{
			Tools: []*mcp.Tool{
				{Name: "trino_query"},
				{Name: "s3_list"},
			},
		}

		cfg := ToolVisibilityConfig{}

		got, err := filterToolVisibility(context.Background(), cfg, "tools/list", result)
		require.NoError(t, err)
		listResult, ok := got.(*mcp.ListToolsResult)
		require.True(t, ok)
		assert.Len(t, listResult.Tools, 2)
	})

	t.Run("global and persona filters stack", func(t *testing.T) {
		result := &mcp.ListToolsResult{
			Tools: []*mcp.Tool{
				{Name: "trino_query"},
				{Name: "trino_delete"},
				{Name: "s3_list"},
			},
		}

		cfg := ToolVisibilityConfig{
			ResolveGlobalDeny: staticDeny("*_delete*"),
			Authenticator:     &NoopAuthenticator{},
			IsToolAllowedForPersona: func(_ context.Context, _ []string, toolName string) bool {
				return toolName != "s3_list"
			},
		}

		ctx := WithPreAuthenticatedUser(context.Background(), &UserInfo{
			UserID: "test", Roles: []string{"analyst"},
		})

		got, err := filterToolVisibility(ctx, cfg, "tools/list", result)
		require.NoError(t, err)
		listResult, ok := got.(*mcp.ListToolsResult)
		require.True(t, ok)
		assert.Len(t, listResult.Tools, 1)
		assert.Equal(t, "trino_query", listResult.Tools[0].Name)
	})

	t.Run("unauthenticated user skips persona filter", func(t *testing.T) {
		result := &mcp.ListToolsResult{
			Tools: []*mcp.Tool{
				{Name: "trino_query"},
				{Name: "s3_list"},
			},
		}

		cfg := ToolVisibilityConfig{
			IsToolAllowedForPersona: func(_ context.Context, _ []string, _ string) bool {
				return false
			},
		}

		// No pre-authenticated user, no authenticator — persona filter should be skipped
		got, err := filterToolVisibility(context.Background(), cfg, "tools/list", result)
		require.NoError(t, err)
		listResult, ok := got.(*mcp.ListToolsResult)
		require.True(t, ok)
		assert.Len(t, listResult.Tools, 2)
	})
}

// TestFilterToolVisibility_CallerWithNoRoles pins #2888: an authenticated
// caller with no roles (No access, a person before the first people load, an
// unverified assigned address, an identity provider stating none) is judged by
// the persona check like anyone else, nil or empty, and lists what it allows.
func TestFilterToolVisibility_CallerWithNoRoles(t *testing.T) {
	for _, roles := range [][]string{nil, {}} {
		var asked bool
		cfg := ToolVisibilityConfig{
			Authenticator: &NoopAuthenticator{},
			IsToolAllowedForPersona: func(_ context.Context, got []string, _ string) bool {
				asked = true
				return len(got) > 0
			},
		}
		ctx := WithPreAuthenticatedUser(context.Background(), &UserInfo{UserID: "p", Roles: roles, NoAccess: roles != nil})
		result := &mcp.ListToolsResult{Tools: []*mcp.Tool{{Name: "apply_knowledge"}, {Name: "trino_execute"}}}
		got, err := filterToolVisibility(ctx, cfg, "tools/list", result)
		require.NoError(t, err)
		listResult, ok := got.(*mcp.ListToolsResult)
		require.True(t, ok)
		assert.True(t, asked, "roles %#v: the persona check was skipped", roles)
		assert.Empty(t, listResult.Tools, "roles %#v: a caller with no roles listed tools", roles)
	}
}

// A caller known only by the request's own credential is judged by the persona
// check, as one the HTTP layer signed in is.
func TestToolsList_FiltersForTheRequestsOwnCredential(t *testing.T) {
	cfg := ToolVisibilityConfig{
		Authenticator: &mockManagedAuth{user: &UserInfo{UserID: "p", Roles: []string{"dp_analyst"}}},
		IsToolAllowedForPersona: func(_ context.Context, roles []string, tool string) bool {
			return slices.Contains(roles, "dp_analyst") && tool == "trino_query"
		},
	}
	got, err := filterToolVisibility(context.Background(), cfg, methodToolsList,
		&mcp.ListToolsResult{Tools: []*mcp.Tool{{Name: "trino_query"}, {Name: "trino_execute"}}})
	require.NoError(t, err)
	list, ok := got.(*mcp.ListToolsResult)
	require.True(t, ok)
	require.Len(t, list.Tools, 1)
	assert.Equal(t, "trino_query", list.Tools[0].Name)
}

// A caller who cannot be checked is not a caller without a sign-in: a list, a
// read and a prompt answer that it cannot be checked now, and serve nothing.
func TestACallerWhoCannotBeCheckedIsServedNothing(t *testing.T) {
	served := func(why error) map[string]mcp.MethodHandler {
		authn := &mockManagedAuth{err: why}
		tools := MCPToolVisibilityMiddleware(ToolVisibilityConfig{
			Authenticator:           authn,
			IsToolAllowedForPersona: func(context.Context, []string, string) bool { return false },
		})
		prompts := MCPPromptVisibilityMiddleware(PromptVisibilityConfig{
			Authenticator: authn,
			ListVisible: func(context.Context, string, []string) []*mcp.Prompt {
				return []*mcp.Prompt{{Name: "global-brief"}}
			},
			GetByName: func(context.Context, string, []string, string, map[string]string) (*mcp.GetPromptResult, bool) {
				return &mcp.GetPromptResult{}, true
			},
		})
		files := MCPManagedResourceMiddleware(ManagedResourceConfig{Authenticator: authn, Store: &mockResourceStore{}})
		answer := func(res mcp.Result) mcp.MethodHandler {
			return func(context.Context, string, mcp.Request) (mcp.Result, error) { return res, nil }
		}
		return map[string]mcp.MethodHandler{
			methodToolsList:     tools(answer(&mcp.ListToolsResult{Tools: []*mcp.Tool{{Name: "trino_execute"}}})),
			methodPromptsList:   prompts(answer(&mcp.ListPromptsResult{})),
			methodPromptsGet:    prompts(answer(&mcp.GetPromptResult{})),
			methodListResources: files(answer(&mcp.ListResourcesResult{Resources: []*mcp.Resource{{URI: "mcp://global/a/b.txt"}}})),
			methodReadResource:  files(answer(&mcp.ReadResourceResult{})),
		}
	}
	requests := map[string]mcp.Request{
		methodPromptsGet:   &mcp.ServerRequest[*mcp.GetPromptParams]{Params: &mcp.GetPromptParams{Name: "global-brief"}},
		methodReadResource: &mcp.ServerRequest[*mcp.ReadResourceParams]{Params: &mcp.ReadResourceParams{URI: "mcp://global/a/b.txt"}},
	}
	for method, handler := range served(fmt.Errorf("the key store: %w", ErrValidationUnavailable)) {
		res, err := handler(context.Background(), method, requests[method])
		require.ErrorContains(t, err, "authentication temporarily unavailable", method)
		assert.NotContains(t, err.Error(), "key store", method)
		assert.Nil(t, res, method)
	}
	for method, handler := range served(errors.New("no token")) {
		res, err := handler(context.Background(), method, requests[method])
		require.NoError(t, err, method)
		assert.NotNil(t, res, method)
	}
}

// staticDeny returns a ResolveGlobalDeny that always yields the given
// patterns, for tests that do not exercise the resolution itself.
func staticDeny(patterns ...string) func(context.Context) []string {
	return func(context.Context) []string { return patterns }
}
