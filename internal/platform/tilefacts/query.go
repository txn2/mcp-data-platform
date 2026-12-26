package tilefacts

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	trinoclient "github.com/txn2/mcp-trino/pkg/client"
	trinotools "github.com/txn2/mcp-trino/pkg/tools"

	"github.com/txn2/mcp-data-platform/internal/jsonnum"
	"github.com/txn2/mcp-data-platform/internal/timewords"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Query is what the tile of a query's rows shows beside the rows.
type Query struct {
	SQL        string `json:"sql"`
	Connection string `json:"connection,omitempty"`
	// Ran is the day and the time in the deployment's zone, in words.
	Ran string `json:"ran"`
	// Sums are the columns that may be added up over rows.
	Sums []string `json:"sums,omitempty"`
	// Exact holds, for a column with a whole number past 2^53, the text of each
	// such value in the order of the rows, and "" for the other rows. The
	// assistant's program reads the rows as JavaScript numbers, which round it,
	// before it hands them to the tile.
	Exact map[string][]string `json:"exact,omitempty"`
	// Reason is why the query failed, as a sentence; empty where the answer
	// has no reason a person could read.
	Reason string `json:"reason,omitempty"`
	// Retry says that the same query may work later.
	Retry bool `json:"retry,omitempty"`
	// QueryID is the failed query's, for an administrator.
	QueryID string `json:"query_id,omitempty"`
}

// Queries adds the facts of a query to the result of the tools that run one.
type Queries struct {
	// Shown says that a tile is set up for a tool. Without one there is nobody
	// to read the facts, and the result is left as it is.
	Shown func(tool string) bool
	// Connection is the connection a call without one runs on.
	Connection func(tool string) string
	// Zone names the deployment's time zone.
	Zone string
}

// Middleware adds the facts on the way out, outside everything that records a
// call, so what is kept of a call stays what it was.
func (q Queries) Middleware() mcp.Middleware {
	zone, err := timewords.Load(q.Zone)
	if err != nil {
		zone = time.UTC // a wrong name is refused when the configuration is read
	}
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			started := time.Now()
			result, err := next(ctx, method, req)
			if err != nil || method != "tools/call" {
				return result, err
			}
			call, ok := req.(*mcp.CallToolRequest)
			if res, isResult := result.(*mcp.CallToolResult); ok && isResult && res != nil && call.Params != nil && q.answers(call.Params.Name) {
				q.add(call.Params.Name, call.Params.Arguments, res, ran(started, zone))
			}
			return result, nil
		}
	}
}

// answers reports whether tool runs a statement and has a tile.
func (q Queries) answers(tool string) bool {
	return (tool == string(trinotools.ToolQuery) || tool == string(trinotools.ToolExecute)) && q.Shown(tool)
}

func (q Queries) add(tool string, args json.RawMessage, res *mcp.CallToolResult, at string) {
	var in trinotools.QueryInput
	if json.Unmarshal(args, &in) != nil || strings.TrimSpace(in.SQL) == "" {
		return
	}
	facts := Query{SQL: strings.TrimSpace(in.SQL), Connection: in.Connection, Ran: at}
	if facts.Connection == "" {
		facts.Connection = q.Connection(tool)
	}
	var out trinotools.QueryOutput
	if toolkit.DecodeStructured(res.StructuredContent, &out) {
		facts.read(out, in.SQL)
	}
	if res.Meta == nil {
		res.Meta = mcp.Meta{}
	}
	res.Meta[Key] = facts
}

func (f *Query) read(out trinotools.QueryOutput, sql string) {
	if out.Error != nil {
		f.Reason, f.Retry, f.QueryID = reason(out.Error), out.Error.Retryable, out.Error.QueryID
		return
	}
	names := make([]string, len(out.Columns))
	for i, c := range out.Columns {
		names[i] = c.Name
	}
	f.Sums = sums(sql, names)
	f.Exact = exact(out.Rows, names)
}

// exact is the columns that hold a value a JavaScript number would round.
func exact(rows []map[string]any, names []string) map[string][]string {
	all := map[string][]string{}
	for _, name := range names {
		if column := exactColumn(rows, name); column != nil {
			all[name] = column
		}
	}
	return all
}

// exactColumn is the text of each such value of a column, in the order of the
// rows, and nil for a column without one.
func exactColumn(rows []map[string]any, name string) []string {
	var column []string
	for i, row := range rows {
		if !rounded(row[name]) {
			continue
		}
		if text, err := wirejson.Marshal(row[name]); err == nil {
			if column == nil {
				column = make([]string, len(rows))
			}
			column[i] = string(text)
		}
	}
	return column
}

// rounded reports whether v is, or holds, a whole number past 2^53.
func rounded(v any) bool {
	switch t := v.(type) {
	case json.Number:
		_, kept := jsonnum.Plain(t).(json.Number)
		return kept
	case []any:
		return slices.ContainsFunc(t, rounded)
	case map[string]any:
		for _, e := range t {
			if rounded(e) {
				return true
			}
		}
	}
	return false
}

// ran is "December 22 at 4:10 PM, Chicago time".
func ran(at time.Time, zone *time.Location) string {
	return at.In(zone).Format("January 2") + " at " + timewords.ClockAt(at, zone)
}

// The parts of Trino's own messages that a person can use.
var (
	position = regexp.MustCompile(`^(?:[A-Z_]+: )?(?:line \d+:\d+: )?`)
	missing  = regexp.MustCompile(`^(Table|Column|Schema|Catalog|Function) '?([^']+?)'? (?:does not exist|cannot be resolved|not registered|not found)`)
)

// reason is why a query failed, in a sentence. Trino's own words are passed on
// only for a mistake in the statement: any other failure can name hosts behind
// the connection, which are not the reader's business.
func reason(e *trinotools.QueryError) string {
	switch {
	case e.StatementTimeout != nil, e.Transport != nil && e.Transport.Kind == trinoclient.TransportTimeout:
		return "It took longer than a query may take."
	case e.Trino != nil && e.Trino.ErrorType == "USER_ERROR":
		return mistake(e.Message)
	case e.Trino != nil && e.Trino.ErrorType == "INSUFFICIENT_RESOURCES":
		return "It needed more than a query may use."
	case e.Category == trinoclient.CategoryUpstreamUnavailable:
		return "The data could not be reached."
	}
	return ""
}

// mistake is Trino's message on a statement as a sentence, without the place
// in the statement.
func mistake(message string) string {
	text, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
	text = position.ReplaceAllString(text, "")
	if text == "" {
		return ""
	}
	if m := missing.FindStringSubmatch(text); m != nil {
		return "The " + strings.ToLower(m[1]) + " " + m[2][strings.LastIndexByte(m[2], '.')+1:] + " does not exist."
	}
	return strings.ToUpper(text[:1]) + strings.TrimRight(text[1:], ".") + "."
}
