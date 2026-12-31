//go:build integration

package conncallsapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// described is an API with three operations, as the gateway reads it.
type described struct{}

var templates = map[string]string{"POST /refunds": "createRefund", "GET /orders/{id}": "getOrder", "POST /orders/search": "searchOrders"}

func (described) OperationTemplate(_ context.Context, _, method, path string) string {
	for key := range templates {
		m, tpl, _ := strings.Cut(key, " ")
		if m == strings.ToUpper(method) && (tpl == path || pathtemplate.Match(path, tpl)) {
			return tpl
		}
	}
	return ""
}

func (described) CallPath(_ context.Context, _, written string) string { return written }

func (d described) OperationKey(ctx context.Context, connection, method, path, id string) string {
	if id != "" {
		return id
	}
	if tpl := d.OperationTemplate(ctx, connection, method, path); tpl != "" {
		return templates[strings.ToUpper(method)+" "+tpl]
	}
	return ""
}

func (described) ResolveOperationRequest(_ context.Context, _, id, _ string, params map[string]string) (method, path string, ok bool) {
	for key, op := range templates {
		if op == id {
			m, tpl, _ := strings.Cut(key, " ")
			p, err := pathtemplate.Fill(tpl, params)
			return m, p.Sent, err == nil
		}
	}
	return "", "", false
}

type row struct {
	who, persona, tool, args, category, runs string
	failed, notKept                          bool
	ago                                      time.Duration
}

func add(t *testing.T, db *sql.DB, connection string, rows ...row) {
	t.Helper()
	for i, r := range rows {
		if r.tool == "" {
			r.tool = "api_invoke_endpoint"
		}
		at := time.Now().Add(-r.ago - time.Duration(i)*time.Second)
		_, err := db.ExecContext(t.Context(), `INSERT INTO audit_logs (id, timestamp, created_date, user_email, persona, tool_name, toolkit_kind,
			connection, parameters, success, error_category, handlers, arguments_not_kept, event_kind)
			VALUES ($1, $2::timestamptz, $2::timestamptz::date, $3, $4, $5, 'api', $6, NULLIF($7, '')::jsonb, $8, $9, NULLIF($10, '')::jsonb, $11, 'mcp_tool_call')`,
			fmt.Sprintf("%s-%d", connection, i), at, r.who, r.persona, r.tool, connection, r.args, !r.failed, r.category, r.runs, r.notKept)
		require.NoError(t, err)
	}
}

func serve(t *testing.T, db *sql.DB) func(method, path, body string, out any) int {
	t.Helper()
	mux := http.NewServeMux()
	api := described{}
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		DB: db, CallName: func(n string) string { return n }, Marks: &apireadop.Store{DB: db},
		Shapes:    &callrun.Evaluator{Shapes: func(string) callrun.Shapes { return callrun.APIShapes{API: api} }},
		Template:  api.OperationTemplate,
		Described: func(context.Context, string) bool { return true },
	})
	return func(method, path, body string, out any) int {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/admin/connections/api/shop/calls/"+path, strings.NewReader(body)))
		if w.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), out), w.Body.String())
		}
		return w.Code
	}
}

func shopCalls(t *testing.T, db *sql.DB) {
	t.Helper()
	add(t, db, "shop",
		row{
			who: "dana@example.com", persona: "analyst", args: `{"method":"post","path":"/refunds","body":{"currency":"USD","amount":700}}`,
			failed: true, category: "input_required", runs: `[{"id":"h1","kind":"policy","script":"Check refunds","outcome":"require_approval","ms":4}]`,
		},
		row{who: "Dana@example.com", persona: "analyst", args: `{"operation_id":"createRefund","body":"{\"currency\":\"EUR\"}"}`},
		row{who: "lee@example.com", persona: "store", args: `{"method":"POST","path":"/refunds","body":"[REDACTED]"}`, notKept: true},
		row{who: "lee@example.com", persona: "store", args: `{"method":"GET","path":"/orders/7"}`, failed: true, category: "timeout"},
		row{who: "lee@example.com", persona: "store", args: `{"method":"POST","path":"/orders/search?page=2"}`},
		row{
			who: "lee@example.com", persona: "store", args: `{"method":"POST","path":"/old/9/find"}`, failed: true, category: "handler_denied",
			runs: `[{"id":"h2","kind":"policy","script":"No old paths","outcome":"deny","ms":1}]`,
		},
		row{who: "kim@example.com", persona: "store", args: `{"method":"POST","path":"/refunds","body":{"currency":"USD","note":"` + strings.Repeat("0123456789abcdef", 200) + `"}}`},
		row{who: "kim@example.com", persona: "store", args: `{"method":"POST","path":"/refunds"}`, ago: 10 * 24 * time.Hour},
	)
	add(t, db, "crm", row{who: "someone@example.com", args: `{"method":"POST","path":"/refunds"}`})
}

// A choice is counted against the calls of the week with the rule the handler
// is matched by, and a call whose values are not known is counted apart
// (#3463).
func TestFit_RealDB(t *testing.T) {
	db := testdb.New(t)
	shopCalls(t, db)
	call := serve(t, db)

	var all Fit
	require.Equal(t, http.StatusOK, call("POST", "fit", `{}`, &all))
	assert.Equal(t, 7, all.Fits, "the call of ten days ago and the other connection's are left out")
	assert.Equal(t, 3, all.People, "an address counts once in any letters")
	assert.True(t, all.All)
	assert.Equal(t, Count{Operation: "createRefund", Calls: 4}, all.Operations[0])

	var usd Fit
	require.Equal(t, http.StatusOK, call("POST", "fit", `{"operations":["createRefund"],"conditions":[{"in":"body","name":"currency","equals":"USD"}]}`, &usd))
	assert.Equal(t, 2, usd.Fits)
	assert.Equal(t, 1, usd.NotKnown, "the connection kept no value of that call")

	var who Fit
	require.Equal(t, http.StatusOK, call("POST", "fit?days=30", `{"personas":["store"],"users":["dana@example.com"],"operations":["POST /refunds"]}`, &who))
	assert.Equal(t, 5, who.Fits, "a persona and a person together")

	assert.Equal(t, http.StatusBadRequest, call("POST", "fit", `{"conditions":[{"in":"head","name":"x","equals":"1"}]}`, nil))
	assert.Equal(t, http.StatusBadRequest, call("POST", "fit?days=0", `{}`, nil))
	assert.Equal(t, http.StatusBadRequest, call("POST", "fit", `[`, nil))
}

// The operations that only read show how many calls they covered, and a path
// that was called can be marked (#3462).
func TestPaths_RealDB(t *testing.T) {
	db := testdb.New(t)
	shopCalls(t, db)
	marks := &apireadop.Store{DB: db}
	require.NoError(t, marks.Add(t.Context(), "shop", "POST", "/orders/search", "sam@example.com"))
	require.NoError(t, marks.Add(t.Context(), "shop", "POST", "/old/{id}/find", "sam@example.com"))
	call := serve(t, db)

	var out Paths
	require.Equal(t, http.StatusOK, call("GET", "paths", "", &out))
	assert.Equal(t, []Path{
		{Method: "POST", Path: "/refunds", Calls: 5, Described: true},
		{Method: "POST", Path: "/old/9/find", Calls: 1, Marked: true},
		{Method: "POST", Path: "/orders/search", Calls: 1, Described: true, Marked: true},
	}, out.Items, "reads are not listed, and a query is cut off")
	require.Len(t, out.Marks, 2)
	assert.Equal(t, []any{1, true, 1, false}, []any{out.Marks[0].Calls, out.Marks[0].Gone, out.Marks[1].Calls, out.Marks[1].Gone})
}

// A test starts from a call that was made: found by person, operation or path,
// with how it ended and who held or refused it (#3464).
func TestRecent_RealDB(t *testing.T) {
	db := testdb.New(t)
	shopCalls(t, db)
	call := serve(t, db)

	var all RecentList
	require.Equal(t, http.StatusOK, call("GET", "recent", "", &all))
	require.Equal(t, 7, all.Total)
	results := make([]string, len(all.Items))
	for i, c := range all.Items {
		results[i] = c.Result + " " + c.By
	}
	assert.Equal(t, []string{"waited Check refunds", "worked ", "worked ", "failed ", "worked ", "refused No old paths", "worked "}, results)
	assert.Equal(t, "POST /refunds", all.Items[1].Line, "a call by operation id shows its path")
	assert.False(t, all.Items[2].ValuesKept)

	var one RecentList
	require.Equal(t, http.StatusOK, call("GET", "recent?q=dana+refund&f.result=worked", "", &one))
	require.Len(t, one.Items, 1)
	assert.Equal(t, "shop-1", one.Items[0].ID)
	assert.Equal(t, http.StatusBadRequest, call("GET", "recent?f.nothing=1", "", nil))
}
