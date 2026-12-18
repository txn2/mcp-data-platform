package trino

import (
	"context"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	trinotools "github.com/txn2/mcp-trino/pkg/tools"
)

// RegisteredSource names the file a table was registered over by
// manage_table register (#3140): its mcp:resource: or mcp:asset: reference,
// "" for a table no registration made. connection is the name the call
// bound.
type RegisteredSource func(ctx context.Context, connection, catalog, schema, table string) string

// registeredSource is the installed lookup; nil names no source.
var registeredSource atomic.Pointer[RegisteredSource]

// SetRegisteredSource installs the lookup trino_describe_table names a
// registered table's file with; nil removes it.
func SetRegisteredSource(fn RegisteredSource) {
	if fn == nil {
		registeredSource.Store(nil)
		return
	}
	registeredSource.Store(&fn)
}

// RegisteredSourceNote adds, to trino_describe_table's answer for a table
// manage_table register made, the reference of the file it reads (#3140):
// the file is what a person or an agent reads and replaces, through the
// platform's own tools, never the storage the table points at.
type RegisteredSourceNote struct {
	// DefaultConn is the connection a call naming none binds.
	DefaultConn string
}

// Before changes nothing.
func (RegisteredSourceNote) Before(ctx context.Context, _ *trinotools.ToolContext) (context.Context, error) {
	return ctx, nil
}

// After names the registered file under a successful describe.
func (n RegisteredSourceNote) After(
	ctx context.Context, tc *trinotools.ToolContext, result *mcp.CallToolResult, handlerErr error,
) (*mcp.CallToolResult, error) {
	if handlerErr != nil || result == nil || result.IsError || tc == nil || tc.Name != trinotools.ToolDescribeTable {
		return result, handlerErr
	}
	in, ok := tc.Input.(trinotools.DescribeTableInput)
	if !ok {
		return result, nil
	}
	p := registeredSource.Load()
	if p == nil {
		return result, nil
	}
	conn := in.Connection
	if conn == "" {
		conn = n.DefaultConn
	}
	if ref := (*p)(ctx, conn, in.Catalog, in.Schema, in.Table); ref != "" {
		result.Content = append(result.Content, &mcp.TextContent{Text: registeredSourceText(ref)})
	}
	return result, nil
}

// registeredSourceText is the note a registered table's describe carries.
func registeredSourceText(ref string) string {
	return "Registered over " + ref + " by manage_table register: that file is the table's source. " +
		"Read it with fetch and change it with its own tool (manage_resource for a resource, manage_asset for an asset); " +
		"a new version of the file is what the table reads next " +
		"when it follows the file (manage_table list says)."
}
