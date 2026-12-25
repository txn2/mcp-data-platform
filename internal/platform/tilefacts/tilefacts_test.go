package tilefacts

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// prompts answers the two lists the questions are read from.
type prompts struct {
	prompt.Store
	byScope map[string][]prompt.Prompt
	asked   []prompt.ListFilter
	err     error
}

func (p *prompts) List(_ context.Context, f prompt.ListFilter) ([]prompt.Prompt, error) {
	p.asked = append(p.asked, f)
	return p.byScope[f.Scope], p.err
}

func facts(t *testing.T, meta mcp.Meta) Platform {
	t.Helper()
	out, ok := meta[Key].(Platform)
	require.True(t, ok)
	return out
}

func TestSources_QuestionsAreThePersonasPromptsFirst(t *testing.T) {
	store := &prompts{byScope: map[string][]prompt.Prompt{
		prompt.ScopePersona: {
			{Name: "week", Content: " How did the stores do last week? "},
			{Name: "by-date", Content: "Sales of {{date}}", Arguments: []prompt.Argument{{Name: "date", Required: true}}},
			{Name: "report", DisplayName: "Weekly report", Content: "Read the sales.\nWrite a report."},
		},
		prompt.ScopeGlobal: {
			{Name: "again", Content: "How did the stores do last week?"},
			{Name: "optional", Content: "Sales of {{region}}", Arguments: []prompt.Argument{{Name: "region"}}},
			{Name: "fourth", Content: "Which stores are open?"},
		},
	}}
	got := facts(t, Sources{Prompts: store, Help: "help@example.com"}.For(context.Background(), "analyst", nil))
	assert.Equal(t, []string{"How did the stores do last week?", "Use the prompt “Weekly report”", "Use the prompt “optional”"}, got.Questions)
	assert.Equal(t, "help@example.com", got.Help)
	require.Len(t, store.asked, 2)
	assert.Equal(t, []string{"analyst"}, store.asked[0].Personas)
	for _, f := range store.asked {
		assert.True(t, *f.Enabled)
		assert.Equal(t, prompt.StatusApproved, f.Status, "a draft is offered to nobody")
		assert.Equal(t, prompt.SourceSystem, f.ExcludeSource)
	}
}

func TestSources_WithoutAPersonaNothingIsRead(t *testing.T) {
	store := &prompts{byScope: map[string][]prompt.Prompt{prompt.ScopeGlobal: {{Content: "Which stores are open?"}}}}
	got := facts(t, Sources{Prompts: store}.For(context.Background(), "", nil))
	assert.Empty(t, got.Questions)
	assert.Empty(t, got.Connections)
	assert.Empty(t, store.asked)
}

func TestSources_AFailingSourceIsLeftOut(t *testing.T) {
	names := func(context.Context, []string) (map[string]string, error) { return nil, errors.New("down") }
	got := facts(t, Sources{Prompts: &prompts{err: errors.New("down")}, Names: names, Help: "the desk"}.
		For(context.Background(), "analyst", []string{"lena@example.com"}))
	assert.Equal(t, Platform{Help: "the desk"}, got)
}

func TestNamesIn_NothingWithoutADatabase(t *testing.T) {
	assert.Nil(t, NamesIn(nil))
}

func TestSources_NamesOnlyThePeopleOfTheAnswer(t *testing.T) {
	var asked []string
	names := func(_ context.Context, a []string) (map[string]string, error) {
		asked = a
		return map[string]string{"lena@example.com": "Lena Fischer"}, nil
	}
	got := facts(t, Sources{Names: names}.For(context.Background(), "", []string{"lena@example.com"}))
	assert.Equal(t, "Lena Fischer", got.People["lena@example.com"])
	assert.Equal(t, []string{"lena@example.com"}, asked)
}

// run sends one call through the middleware and answers what the tile gets.
func run(t *testing.T, shown bool, tool, args string, answer any) (Query, bool) {
	t.Helper()
	q := Queries{
		Shown: func(string) bool { return shown }, Connection: func(string) string { return "warehouse" }, Zone: "America/Chicago",
	}
	raw, err := json.Marshal(answer)
	require.NoError(t, err)
	next := func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.CallToolResult{StructuredContent: json.RawMessage(raw)}, nil
	}
	res, err := q.Middleware()(next)(context.Background(), "tools/call",
		&mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: tool, Arguments: json.RawMessage(args)}})
	require.NoError(t, err)
	result, ok := res.(*mcp.CallToolResult)
	require.True(t, ok)
	got, has := result.Meta[Key].(Query)
	return got, has
}

func TestQueries_AddTheQuery(t *testing.T) {
	answer := map[string]any{"columns": []map[string]string{{"name": "store"}, {"name": "sales"}, {"name": "price"}}}
	got, ok := run(t, true, "trino_query", `{"sql":" SELECT store, sum(x) AS sales, avg(p) AS price FROM t GROUP BY 1 ","connection":"sales"}`, answer)
	require.True(t, ok)
	assert.Equal(t, "SELECT store, sum(x) AS sales, avg(p) AS price FROM t GROUP BY 1", got.SQL)
	assert.Equal(t, "sales", got.Connection)
	assert.Equal(t, []string{"sales"}, got.Sums)
	assert.Contains(t, got.Ran, ", Chicago time")

	got, ok = run(t, true, "trino_execute", `{"sql":"SELECT 1"}`, nil)
	require.True(t, ok)
	assert.Equal(t, "warehouse", got.Connection, "a call without a connection runs on the default one")
}

func TestQueries_AddNothingWithoutATileOrAStatement(t *testing.T) {
	for name, c := range map[string]struct {
		shown      bool
		tool, args string
	}{
		"no tile":       {false, "trino_query", `{"sql":"SELECT 1"}`},
		"another tool":  {true, "platform_info", `{"sql":"SELECT 1"}`},
		"no statement":  {true, "trino_query", `{"sql":" "}`},
		"unread values": {true, "trino_query", `[]`},
	} {
		_, ok := run(t, c.shown, c.tool, c.args, nil)
		assert.False(t, ok, name)
	}
}

func TestQueries_LeaveAFailedCallAlone(t *testing.T) {
	down := errors.New("down")
	next := func(context.Context, string, mcp.Request) (mcp.Result, error) { return nil, down }
	_, err := Queries{Shown: func(string) bool { return true }}.Middleware()(next)(context.Background(), "tools/call", &mcp.CallToolRequest{})
	assert.ErrorIs(t, err, down)
}

func TestQueries_ReasonIsForAPerson(t *testing.T) {
	failed := func(category, kind, message string, more map[string]any) map[string]any {
		e := map[string]any{"category": category, "message": message, "trino": map[string]any{"error_type": kind}, "query_id": "q1"}
		maps.Copy(e, more)
		return map[string]any{"error": e}
	}
	for want, answer := range map[string]map[string]any{
		"The table receipts_dayly does not exist.":         failed("client_input", "USER_ERROR", "USER_ERROR: line 1:15: Table 'hive.default.receipts_dayly' does not exist", nil),
		"The column totl does not exist.":                  failed("client_input", "USER_ERROR", "USER_ERROR: line 1:8: Column 'totl' cannot be resolved", nil),
		"Mismatched input 'FORM'. Expecting: ',', 'FROM'.": failed("client_input", "USER_ERROR", "USER_ERROR: line 1:10: mismatched input 'FORM'. Expecting: ',', 'FROM'", nil),
		"It needed more than a query may use.":             failed("upstream_unavailable", "INSUFFICIENT_RESOURCES", "Query exceeded memory on worker-3.internal", nil),
		"The data could not be reached.":                   failed("upstream_unavailable", "EXTERNAL", "Connection to db-1.internal:5432 refused", nil),
		"It took longer than a query may take.":            failed("client_input", "", "deadline", map[string]any{"trino": nil, "statement_timeout": map[string]any{"elapsed_ms": 1}}),
		"":                                                 failed("internal", "INTERNAL_ERROR", "NullPointerException at node-2.internal", nil),
	} {
		got, ok := run(t, true, "trino_query", `{"sql":"SELECT 1"}`, answer)
		require.True(t, ok)
		assert.Equal(t, want, got.Reason)
		assert.Equal(t, "q1", got.QueryID)
	}
}

func TestRan(t *testing.T) {
	zone, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	assert.Equal(t, "December 22 at 4:10 PM, Chicago time", ran(time.Date(2026, 12, 22, 22, 10, 0, 0, time.UTC), zone))
}

func TestSums(t *testing.T) {
	for sql, want := range map[string][]string{
		"SELECT store, sum(total) AS a, count(*) AS b FROM t GROUP BY 1":                                              {"a", "b"},
		"SELECT s, sum(x) - sum(y) a, sum(z) FILTER (WHERE week(d) = 3) AS b FROM t GROUP BY s":                       {"a", "b"},
		"SELECT s, round(coalesce(sum(x), 0) / 1000, 1) AS a, CAST(count_if(o) AS decimal(10,2)) b FROM t GROUP BY s": {"a", "b"},
		"WITH d AS (SELECT avg(x) AS k FROM r UNION SELECT 1) SELECT s, (sum(k)) a, sum(sum(k)) OVER () AS b FROM d":  {"a"},
		"SELECT s, avg(x) AS a, count(DISTINCT p) AS b FROM t GROUP BY s":                                             nil,
		"SELECT s, sum(x) / sum(y) AS a, sum(x) + price AS b FROM t GROUP BY s, price":                                nil,
		"SELECT s, x AS a, 100 * sum(x) AS b FROM t":                                                                  nil,
		"SELECT s, sum(x) a, sum(y) b FROM t GROUP BY ROLLUP (s)":                                                     nil,
		"SELECT s, sum(x) a, sum(y) b FROM t GROUP BY s UNION ALL SELECT s, sum(x), sum(y) FROM u GROUP BY s":         nil,
		"SELECT DISTINCT s, sum(x) a, sum(y) b FROM t GROUP BY s, r":                                                  nil,
		"SELECT * FROM t": nil,
		"SHOW TABLES":     nil,
		"SELECT s, sum(x -- the total, before tax\n) AS a, ', sum(' AS b FROM t": {"a"},
		"SELECT s, sum(x": nil,
	} {
		assert.Equal(t, want, sums(sql, []string{"s", "a", "b"}), sql)
	}
	assert.Nil(t, sums("", []string{"a"}))
}

// TestQueries_SendWhatAJavaScriptNumberWouldRound: the values past 2^53 go to
// the tile as text, in the order of the rows, and no others do.
func TestQueries_SendWhatAJavaScriptNumberWouldRound(t *testing.T) {
	answer := json.RawMessage(`{"columns":[{"name":"id","type":"bigint"},{"name":"n","type":"bigint"},{"name":"list","type":"array(bigint)"},{"name":"row","type":"row(a bigint)"}],
		"rows":[{"id":9007199254740993,"n":9007199254740992,"list":[1,9007199254740993],"row":{"a":1}},{"id":7,"n":1.5,"list":null,"row":{"a":-9007199254740993}},{"id":-9007199254740993,"n":null,"list":[2],"row":null}]}`)
	got, ok := run(t, true, "trino_query", `{"sql":"SELECT 1"}`, answer)
	require.True(t, ok)
	assert.Equal(t, map[string][]string{
		"id":   {"9007199254740993", "", "-9007199254740993"},
		"list": {"[1,9007199254740993]", "", ""},
		"row":  {"", `{"a":-9007199254740993}`, ""},
	}, got.Exact)

	got, ok = run(t, true, "trino_query", `{"sql":"SELECT 1"}`, json.RawMessage(`{"columns":[{"name":"id","type":"bigint"}],"rows":[{"id":7}]}`))
	require.True(t, ok)
	assert.Empty(t, got.Exact)
}
