package toollist_test

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

func server() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	for _, name := range []string{"shown", "secret_one"} {
		mcp.AddTool(s, &mcp.Tool{Name: name, Title: "Title of " + name, Description: "its own words"},
			func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
				return nil, nil, nil
			})
	}
	s.AddReceivingMiddleware(middleware.MCPDescriptionOverrideMiddlewareDynamic(func(context.Context) map[string]string {
		return map[string]string{"shown": "other words"}
	}))
	s.AddReceivingMiddleware(middleware.MCPToolVisibilityMiddleware(middleware.ToolVisibilityConfig{
		ResolveGlobalDeny: func(context.Context) []string { return []string{"secret_*"} },
	}))
	return s
}

func TestListLeavesNothingOut(t *testing.T) {
	tools, err := toollist.List(t.Context(), server())
	require.NoError(t, err)
	require.Len(t, tools, 2)
	for _, tool := range tools {
		assert.Equal(t, "its own words", tool.Description)
	}
}

// A client's list stays what it was.
func TestAClientsListIsNotTheWhole(t *testing.T) {
	near, far := mcp.NewInMemoryTransports()
	_, err := server().Connect(t.Context(), near, nil)
	require.NoError(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(t.Context(), far, nil)
	require.NoError(t, err)
	got, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, got.Tools, 1)
	assert.Equal(t, "other words", got.Tools[0].Description)
}

func TestTitles(t *testing.T) {
	names := &toollist.Names{Server: server()}
	assert.Equal(t, "Title of shown", names.Titles(t.Context()).Of("shown"))
	assert.Equal(t, "Gone", names.Titles(t.Context()).Of("gone"))
	for name, want := range map[string]string{
		"old_api_call": "Old Api Call", "crm__list_items": "Crm List Items", "endpoint:orders_in": "endpoint:orders_in", "": "", "__": "__",
	} {
		assert.Equal(t, want, toollist.Titles(nil).Of(name), name)
	}
	assert.Equal(t, []string{"trino_query"}, toollist.Titles{"trino_query": "Run a query", "search": "Search"}.Holding("QUERY"))
	assert.Nil(t, (&toollist.Names{}).Titles(t.Context()))
	assert.Equal(t, "A", toollist.Title(&mcp.Tool{Name: "a", Annotations: &mcp.ToolAnnotations{Title: "A"}}))
	assert.Equal(t, "a", toollist.Title(&mcp.Tool{Name: "a"}))
}
