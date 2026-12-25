// Package trinotool registers mcp-trino's tools with what a failed statement reported kept in the result.
//
// mcp-trino classifies a failed statement (Trino's error type and name, how
// the connection failed, the statement timeout) in the tool's typed output,
// beside an error result. The MCP SDK drops the output of an error result from
// 1.9, and with it whether a run's failure is the script's or the upstream's
// and whether it is worth another attempt. The tools are therefore
// registered through toolkit.AddTool, which keeps it, over the same handler
// chain mcp-trino's own registration runs. Each call is given its connection's
// name and bounds on the way.
package trinotool

import (
	"cmp"
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"
	trinotools "github.com/txn2/mcp-trino/pkg/tools"

	"github.com/txn2/mcp-data-platform/internal/siteaddr"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Presentation is how a deployment overrides what the tools advertise; a tool
// it does not name keeps mcp-trino's own.
type Presentation struct {
	Titles       map[trinotools.ToolName]string
	Descriptions map[trinotools.ToolName]string
	Annotations  map[trinotools.ToolName]*mcp.ToolAnnotations
	// Bounds is the name a call's connection is served under and what a
	// statement on it may take; nil leaves each call as it came.
	Bounds func(connection string) (name string, bounds Bounds)
}

// Bounds is the rows and time of a statement: what one that names none gets,
// and the most one may ask for (#3472).
type Bounds struct {
	Rows, MostRows int
	Time, MostTime time.Duration
}

func (b Bounds) apply(rows, seconds *int) {
	if *rows <= 0 {
		*rows = b.Rows
	}
	if *seconds <= 0 {
		*seconds = int(b.Time.Seconds())
	}
	*rows = min(*rows, b.MostRows)
	*seconds = max(1, min(*seconds, int(b.MostTime.Seconds())))
}

// bind writes the connection and its bounds into a call.
func (p Presentation) bind(in any) {
	if p.Bounds == nil {
		return
	}
	var b Bounds
	switch in := in.(type) {
	case *trinotools.QueryInput:
		in.Connection, b = p.Bounds(in.Connection)
		b.apply(&in.Limit, &in.TimeoutSeconds)
	case *trinotools.ExecuteInput:
		in.Connection, b = p.Bounds(in.Connection)
		b.apply(&in.Limit, &in.TimeoutSeconds)
	case *trinotools.BrowseInput:
		in.Connection, _ = p.Bounds(in.Connection)
	case *trinotools.DescribeTableInput:
		in.Connection, _ = p.Bounds(in.Connection)
	}
}

// Register registers the Trino tools on s over tk.
func Register(s *mcp.Server, tk *trinotools.Toolkit, p Presentation) {
	add[trinotools.QueryInput](s, tk, trinotools.ToolQuery, p)
	add[trinotools.ExecuteInput](s, tk, trinotools.ToolExecute, p)
	add[trinotools.BrowseInput](s, tk, trinotools.ToolBrowse, p)
	add[trinotools.DescribeTableInput](s, tk, trinotools.ToolDescribeTable, p)
}

func add[In any](s *mcp.Server, tk *trinotools.Toolkit, name trinotools.ToolName, p Presentation) {
	annotations := p.Annotations[name]
	if annotations == nil {
		annotations = trinotools.DefaultAnnotations(name)
	}
	toolkit.AddTool(s, &mcp.Tool{
		Name:         string(name),
		Title:        cmp.Or(p.Titles[name], trinotools.DefaultTitle(name)),
		Description:  cmp.Or(p.Descriptions[name], trinotools.DefaultDescription(name)),
		Annotations:  annotations,
		Icons:        trinotools.DefaultIcons(),
		OutputSchema: trinotools.DefaultOutputSchema(name),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		p.bind(&in)
		return tk.Call(ctx, req, name, in)
	})
}

// SameServer reports whether to reaches the server from does, protected on the
// way at least as well: a password entered for from may go to it.
func SameServer(to, from trinoclient.Config) bool {
	return siteaddr.Host(to.Host) == siteaddr.Host(from.Host) && to.Port == from.Port &&
		(to.SSL || !from.SSL) && (to.SSLVerify || !from.SSLVerify)
}
