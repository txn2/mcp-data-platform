package trino

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	trinotools "github.com/txn2/mcp-trino/pkg/tools"
)

// TestRegisteredSourceNote is #3140: a describe of a registered table names
// the file it reads, with the connection a call binds when it names none; a
// table no registration made, another tool and a failed call are left as
// they were.
func TestRegisteredSourceNote(t *testing.T) {
	var asked []string
	SetRegisteredSource(func(_ context.Context, conn, catalog, schema, table string) string {
		asked = append(asked, conn+"|"+catalog+"."+schema+"."+table)
		if table == "orders" {
			return "mcp:resource:r1"
		}
		return ""
	})
	t.Cleanup(func() { SetRegisteredSource(nil) })
	n := RegisteredSourceNote{DefaultConn: "acme"}
	ctx := context.Background()
	describe := func(in trinotools.DescribeTableInput) *mcp.CallToolResult {
		res := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "columns"}}}
		got, err := n.After(ctx, trinotools.NewToolContext(trinotools.ToolDescribeTable, in), res, nil)
		require.NoError(t, err)
		return got
	}

	res := describe(trinotools.DescribeTableInput{Catalog: "scratch", Schema: "tables", Table: "orders"})
	require.Len(t, res.Content, 2)
	text, ok := res.Content[1].(*mcp.TextContent)
	require.True(t, ok, "%T", res.Content[1])
	note := text.Text
	assert.Contains(t, note, "mcp:resource:r1")
	assert.Contains(t, note, "manage_table register")
	assert.Equal(t, "acme|scratch.tables.orders", asked[0])

	assert.Len(t, describe(trinotools.DescribeTableInput{Connection: "other", Catalog: "c", Schema: "s", Table: "plain"}).Content, 1)
	assert.Equal(t, "other|c.s.plain", asked[1])

	failed := &mcp.CallToolResult{IsError: true}
	got, err := n.After(ctx, trinotools.NewToolContext(trinotools.ToolDescribeTable, trinotools.DescribeTableInput{Table: "orders"}), failed, nil)
	require.NoError(t, err)
	assert.Empty(t, got.Content)

	boom := errors.New("boom")
	_, err = n.After(ctx, trinotools.NewToolContext(trinotools.ToolDescribeTable, trinotools.DescribeTableInput{Table: "orders"}), nil, boom)
	assert.ErrorIs(t, err, boom)

	other := &mcp.CallToolResult{}
	got, err = n.After(ctx, trinotools.NewToolContext(trinotools.ToolQuery, trinotools.QueryInput{}), other, nil)
	require.NoError(t, err)
	assert.Empty(t, got.Content)

	ctx2, err := n.Before(ctx, nil)
	require.NoError(t, err)
	assert.Equal(t, ctx, ctx2)

	SetRegisteredSource(nil)
	assert.Len(t, describe(trinotools.DescribeTableInput{Table: "orders"}).Content, 1)
}
