package scriptplan

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// keyPlanned marks an answer that stands for a call the plan recorded.
const keyPlanned = "planned"

// keyStatus is the upstream's answer code.
const keyStatus = "status"

// plannedAnswer is what the script is handed for a call that was recorded: a
// success with nothing in it, marked as planned.
func plannedAnswer(tool string) *mcp.CallToolResult {
	switch tool {
	case "api_invoke_endpoint":
		return callrun.Answered(map[string]any{keyStatus: http.StatusOK, "body": map[string]any{}, keyPlanned: true})
	case "graphql_query":
		return callrun.Answered(map[string]any{keyStatus: http.StatusOK, "data": map[string]any{}, keyPlanned: true})
	}
	return callrun.Answered(plannedRows())
}

// plannedRows is a statement's answer, and any other tool's: no rows.
func plannedRows() map[string]any {
	return map[string]any{"columns": []any{}, "rows": []any{}, "row_count": 0, keyPlanned: true}
}

// plannedStatement is a held statement's answer, a batch's one for each of
// its statements.
func plannedStatement(name string, args map[string]any) map[string]any {
	list, _ := args["statements"].([]any)
	if name != scriptsession.AppDBBatch || len(list) == 0 {
		return plannedRows()
	}
	results := make([]any, len(list))
	for i := range results {
		results[i] = plannedRows()
	}
	return map[string]any{"results": results, keyPlanned: true}
}
