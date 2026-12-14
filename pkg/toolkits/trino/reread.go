package trino

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"
	trinotools "github.com/txn2/mcp-trino/pkg/tools"

	"github.com/txn2/mcp-data-platform/internal/sqltables"
)

// Trino plans a read of a partitioned table in two steps: it lists the
// partitions, then loads each one. A partition unregistered between the two
// fails the statement, and it does each time webhook retention takes a window
// out of a source's table while someone is reading it (#3037). The failure
// comes before any row is returned, and the same statement planned again lists
// the partitions that are left, so a statement that only reads is run again.

// partitionDropped is the name Trino gives that failure, from
// io.trino.plugin.hive.HiveErrorCode.
const partitionDropped = "HIVE_PARTITION_DROPPED_DURING_QUERY"

// maxRereads is how many more times a read is run. A retention pass takes out
// one window after another, so a second plan can meet the next one.
const maxRereads = 3

// RereadMiddleware runs a trino_query again when a partition it had listed was
// unregistered while it was planned. It is the innermost tools/call layer, so
// a call is authorized, counted and audited once however many times it is run.
func RereadMiddleware() mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			if method != methodToolsCall || !readsTables(req) {
				return res, err
			}
			for range maxRereads {
				if err != nil || !lostPartition(res) || ctx.Err() != nil {
					break
				}
				res, err = next(ctx, method, req)
			}
			return res, err
		}
	}
}

// readsTables reports a trino_query whose statement only reads.
func readsTables(req mcp.Request) bool {
	call, ok := req.(*mcp.CallToolRequest)
	if !ok || call.Params == nil || call.Params.Name != string(trinotools.ToolQuery) {
		return false
	}
	var in struct {
		SQL string `json:"sql"`
	}
	return json.Unmarshal(call.Params.Arguments, &in) == nil && sqltables.IsRead(in.SQL)
}

// lostPartition reports a result that failed because a partition went while
// the statement was planned.
func lostPartition(res mcp.Result) bool {
	result, ok := res.(*mcp.CallToolResult)
	if !ok || result == nil || !result.IsError {
		return false
	}
	out := queryOutput(result.StructuredContent)
	return out != nil && out.Error != nil && out.Error.Trino != nil && out.Error.Trino.ErrorName == partitionDropped
}

// reread runs a statement of the platform's own, again when it only reads and
// a partition went while it was planned.
func reread(ctx context.Context, sql string, run func() (*trinoclient.QueryResult, error)) (*trinoclient.QueryResult, error) {
	res, err := run()
	if !sqltables.IsRead(sql) {
		return res, err
	}
	for range maxRereads {
		class, failed := trinoclient.Classify(err)
		if !failed || class.Trino == nil || class.Trino.ErrorName != partitionDropped || ctx.Err() != nil {
			break
		}
		res, err = run()
	}
	return res, err
}
