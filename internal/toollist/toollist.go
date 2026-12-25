// Package toollist reads every tool the server has, the way the tools
// describe themselves: the hidden ones too, and before a description written
// in the portal or the configuration file replaces the tool's own (#3441,
// #3442). It is for administrators; what an assistant gets is tools/list.
package toollist

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/inprocess"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// List reads the tools of server.
func List(ctx context.Context, server *mcp.Server) ([]*mcp.Tool, error) {
	near, far := mcp.NewInMemoryTransports()
	served, err := server.Connect(mcpcontext.WithWholeToolList(ctx), near, nil)
	if err != nil {
		return nil, fmt.Errorf("listing the tools: %w", err)
	}
	untrack := inprocess.Track(served)
	defer untrack()
	defer func() { _ = served.Close() }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "admin-tools", Version: "v1"}, nil).Connect(ctx, far, nil)
	if err != nil {
		return nil, fmt.Errorf("listing the tools: %w", err)
	}
	defer func() { _ = session.Close() }()
	var out []*mcp.Tool
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return nil, fmt.Errorf("listing the tools: %w", err)
		}
		out = append(out, tool)
	}
	return out, nil
}
