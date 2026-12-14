// Package trinotool registers mcp-trino's trino_query and trino_execute with
// what a failed statement reported kept in the result.
//
// mcp-trino classifies a failed statement (Trino's error type and name, how
// the connection failed, the statement timeout) in the tool's typed output,
// beside an error result. The MCP SDK drops the output of an error result from
// 1.9, and with it whether a run's failure is the script's or the upstream's
// and whether it is worth another attempt. These two tools are therefore
// registered through toolkit.AddTool, which keeps it, over the same handler
// chain mcp-trino's own registration runs.
package trinotool

import (
	"cmp"
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	trinotools "github.com/txn2/mcp-trino/pkg/tools"

	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Presentation is how a deployment overrides what the tools advertise; a tool
// it does not name keeps mcp-trino's own.
type Presentation struct {
	Titles       map[trinotools.ToolName]string
	Descriptions map[trinotools.ToolName]string
	Annotations  map[trinotools.ToolName]*mcp.ToolAnnotations
}

// Register registers trino_query and trino_execute on s over tk.
func Register(s *mcp.Server, tk *trinotools.Toolkit, p Presentation) {
	add[trinotools.QueryInput](s, tk, trinotools.ToolQuery, p)
	add[trinotools.ExecuteInput](s, tk, trinotools.ToolExecute, p)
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
		return tk.Call(ctx, req, name, in)
	})
}
