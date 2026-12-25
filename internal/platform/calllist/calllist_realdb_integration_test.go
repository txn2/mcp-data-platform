//go:build integration

package calllist

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// catalogOf holds one table; it stands in for the catalog of tables, which has
// tests of its own.
type catalogOf struct{ removed int }

const heldTable = "mcp:dataset:(trino,warehouse,sales.weekly.totals)"

func (*catalogOf) CreateCuratedQuery(context.Context, []string, string, string, string) (string, error) {
	return heldTable, nil
}

func (c *catalogOf) RemoveCuratedQuery(context.Context, []string, string, string) error {
	c.removed++
	return nil
}

func (*catalogOf) HeldDatasets(_ context.Context, refs []string) ([]string, error) {
	return slices.DeleteFunc(slices.Clone(refs), func(r string) bool { return r != heldTable }), nil
}

type fixture struct {
	db  *sql.DB
	mux *http.ServeMux
	id  map[string]string
}

func (f fixture) send(t *testing.T, method, user, path string, into any) int {
	t.Helper()
	r := httptest.NewRequest(method, path, http.NoBody)
	r.Header.Set("X-User", user)
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	if w.Code == http.StatusOK && into != nil {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func (f fixture) get(t *testing.T, user, path string, into any) int {
	t.Helper()
	return f.send(t, http.MethodGet, user, path, into)
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{db: testdb.New(t), mux: http.NewServeMux(), id: map[string]string{}}
	calls := callrecord.NewPostgresStore(f.db, callrecord.Config{})
	exec := func(q string, args ...any) {
		_, err := f.db.Exec(q, args...)
		require.NoError(t, err)
	}
	add := func(name, user, session, kind, connection, statement string, minutes int, ok bool, targets string) {
		var id string
		require.NoError(t, f.db.QueryRow(`INSERT INTO call_records
			(event_id, kind, tool_name, connection, statement, method, path, purpose, user_id, user_email, session_id, success, targets, created_at)
			VALUES ($1, $2, 'tool', $3, $4, CASE WHEN $2 = 'api' THEN 'GET' WHEN $2 = 'graphql' THEN 'QUERY' ELSE '' END,
			        CASE WHEN $2 = 'api' THEN '/v1/forecast' ELSE '' END, $5, $6, $6 || '@example.com', $7, $8, $9::jsonb, NOW() - make_interval(mins => $10))
			RETURNING id::text`, name, kind, connection, statement, "Purpose of "+name, user, session, ok, targets, minutes).Scan(&id))
		f.id[name] = id
	}
	held := `["` + heldTable + `"]`
	add("used", "ann", "s1", "sql", "warehouse", "SELECT 1 FROM totals", 10, true, held)
	add("draft", "ann", "s1", "sql", "warehouse", "SELECT 2 FROM other", 30, true, `["mcp:dataset:(trino,warehouse,a.b.c)"]`)
	add("better", "ann", "s1", "sql", "warehouse", "SELECT 3 FROM other", 20, true, `["mcp:dataset:(trino,warehouse,a.b.c)"]`)
	add("broken", "ann", "s1", "sql", "lake", "SELECT oops", 3000, false, `[]`)
	add("graph", "ann", "s2", "graphql", "shop", "{ orders }", 40, true, `[]`)
	add("request", "ann", "s2", "api", "weather", "", 50, true, `["api:weather:GET /v1/forecast"]`)
	add("published", "ann", "s3", "sql", "warehouse", "SELECT 4", 60, true, held)
	add("bens", "ben", "s9", "sql", "payroll", "SELECT salary", 5, true, held)
	exec(`UPDATE call_records SET promoted_urn = 'x', promoted_by = 'dana@example.com', promoted_at = NOW() WHERE event_id = 'published'`)
	for _, used := range []string{"used", "graph", "request", "published", "bens"} {
		exec(`INSERT INTO memory_records (id, created_by, persona, dimension, content, category, confidence, source, metadata, status)
			VALUES ($1, 'x', 'x', 'knowledge', 'x', 'data_quality', 'high', 'agent', jsonb_build_object('sources', jsonb_build_array('mcp:call:' || $1)), 'active')`, used)
	}
	exec(`INSERT INTO call_record_reuse (call_record_id, session_id) VALUES ($1, 'x'), ($1, 'y')`, f.id["request"])
	exec(`INSERT INTO users (email, first_name) VALUES ('ben@example.com', 'Benjamin')`)

	open := func(h http.Handler) http.Handler { return h }
	Mount(f.mux, Deps{
		DB: f.db, Calls: calls, Promoter: callrecord.NewPromoter(calls, &catalogOf{}, nil), Wrap: open, AdminWrap: open, RetentionDays: 30,
		ToolTitle: func(_ context.Context, tool string) string { return "Title of " + tool },
		Describe: func(_ *http.Request, connection, operation string, everyones bool) (Asked, bool) {
			return Asked{OperationID: operation, Method: "GET", Path: "/v1/forecast", Summary: "Get the weekly forecast"}, connection == "weather" && !everyones
		},
		Session: func(_ context.Context, id string) (string, error) { return "About " + id, nil },
		Caller:  func(r *http.Request) string { return r.Header.Get("X-User") },
	})
	return f
}

func names(l List) []string {
	out := []string{}
	for _, it := range l.Items {
		out = append(out, it.EventID)
	}
	return out
}

func numbers(values []listquery.Value) map[string]int {
	out := map[string]int{}
	for _, v := range values {
		out[v.Value] = v.Count
	}
	return out
}

func TestList_SaysWhatBecameOfEachCall_RealDB(t *testing.T) {
	f := newFixture(t)
	var l List
	require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/calls/list", &l))
	assert.Equal(t, []string{"used", "better", "draft", "graph", "request", "published", "broken"}, names(l))
	assert.Equal(t, 30, l.RetentionDays)
	assert.Equal(t, []listquery.Value{{Value: "tool", Label: "Title of tool", Count: 7}}, l.Filters["tool"])
	assert.Equal(t, map[string]int{"satisfied": 4, "ran": 1, "superseded": 1, "failed": 1}, numbers(l.Filters["result"]))
	assert.Equal(t, map[string]int{"waiting": 2, "published": 1, "never": 1, "": 3}, numbers(l.Filters["review"]), "a GraphQL call does not wait")
	assert.Equal(t, map[string]int{"sql": 5, "api": 1, "graphql": 1}, numbers(l.Filters["kind"]))
	assert.Equal(t, map[string]int{"warehouse": 4, "lake": 1, "shop": 1, "weather": 1}, numbers(l.Filters["connection"]))
	for path, want := range map[string][]string{
		"?f.review=waiting&sort=-reuse": {"request", "used"},
		"?f.result=superseded":          {"draft"},
		"?f.at=24h&f.result=failed":     {},
		"?q=forecast":                   {"request"},
		"?q=salary":                     {},
		"?sort=result&per_page=2":       {"broken", "better"},
		"?f.session=s2":                 {"graph", "request"},
	} {
		var l List
		require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/calls/list"+path, &l), path)
		assert.Equal(t, want, names(l), path)
	}
}

func TestCall_IsItsPersonsAlone_RealDB(t *testing.T) {
	f := newFixture(t)
	var l List
	require.Equal(t, 200, f.get(t, "ben", "/api/v1/portal/calls/list", &l))
	assert.Equal(t, []string{"bens"}, names(l))
	assert.Equal(t, 1, l.All)
	assert.Equal(t, map[string]int{"payroll": 1}, numbers(l.Filters["connection"]))
	assert.Equal(t, 400, f.get(t, "ben", "/api/v1/portal/calls/list?f.person=ann@example.com", nil))
	assert.Equal(t, 401, f.get(t, "", "/api/v1/portal/calls/list", nil))
	assert.Equal(t, 404, f.get(t, "ben", "/api/v1/portal/calls/"+f.id["used"]+"/page", nil))
	assert.Equal(t, 404, f.send(t, http.MethodPost, "ben", "/api/v1/portal/calls/"+f.id["published"]+"/unpublish", nil))
	var p Page
	require.Equal(t, 200, f.get(t, "ben", "/api/v1/portal/calls/"+f.id["bens"]+"/page", &p))
	assert.Equal(t, Queue{Total: 1, Position: 1}, p.Queue, "the queue of a person holds their own calls")

	require.Equal(t, 200, f.get(t, "", "/api/v1/admin/calls/list?sort=-person&per_page=1", &l))
	assert.Equal(t, "ben@example.com", l.Items[0].UserEmail)
	_, err := f.db.Exec(`UPDATE users SET first_name = 'Aaron' WHERE email = 'ben@example.com'`)
	require.NoError(t, err)
	require.Equal(t, 200, f.get(t, "", "/api/v1/admin/calls/list?sort=person&per_page=1", &l))
	assert.Equal(t, "ben@example.com", l.Items[0].UserEmail, "people are sorted by the name shown")
	_, err = f.db.Exec(`UPDATE users SET first_name = 'Benjamin' WHERE email = 'ben@example.com'`)
	require.NoError(t, err)
	require.Equal(t, 200, f.get(t, "", "/api/v1/admin/calls/list?q=benjamin", &l))
	assert.Equal(t, []string{"bens"}, names(l))
	assert.Equal(t, 8, l.All)
}

func TestPage_AndTakingBack_RealDB(t *testing.T) {
	f := newFixture(t)
	page := func(name string) (p Page) {
		require.Equal(t, 200, f.get(t, "", "/api/v1/admin/calls/"+f.id[name]+"/page", &p))
		return p
	}
	p := page("bens")
	assert.Equal(t, "About s9", p.SessionTitle)
	assert.Equal(t, []string{heldTable}, p.Reads)
	assert.Empty(t, p.Blocked)
	assert.Equal(t, Queue{Total: 3, Position: 2, Previous: f.id["request"], Next: f.id["used"]}, p.Queue)
	assert.Equal(t, callrecord.BlockedNotInCatalog, page("draft").Blocked)
	assert.Equal(t, Queue{Total: 3, Next: f.id["request"]}, page("draft").Queue)

	act := func(name, action string) int {
		return f.send(t, http.MethodPost, "ann", fmt.Sprintf("/api/v1/portal/calls/%s/%s", f.id[name], action), nil)
	}
	mine := func(name string) (p Page) {
		require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/calls/"+f.id[name]+"/page", &p))
		return p
	}
	decided := func(name, what, by string) {
		_, err := f.db.Exec(`UPDATE call_records SET `+what+`_by = $2 WHERE event_id = $1`, name, by)
		require.NoError(t, err)
	}
	assert.False(t, mine("published").CanTakeBack, "an administrator published it")
	assert.True(t, page("published").CanTakeBack)
	assert.Equal(t, 403, act("published", "unpublish"))
	assert.Equal(t, callrecord.ReviewPublished, page("published").Review)
	decided("published", "promoted", "ann@example.com")
	assert.True(t, mine("published").CanTakeBack)
	assert.Equal(t, 200, act("published", "unpublish"))
	assert.Equal(t, callrecord.ReviewWaiting, page("published").Review)
	assert.Equal(t, 409, act("published", "unpublish"))
	assert.Equal(t, 409, act("published", "put-back"))
	_, err := f.db.Exec(`UPDATE call_records SET rejected_at = NOW(), rejected_by = 'x', rejection_note = 'old' WHERE event_id = 'used'`)
	require.NoError(t, err)
	assert.Equal(t, 403, act("used", "put-back"))
	assert.Equal(t, "old", mine("used").RejectionNote)
	assert.Equal(t, 200, f.send(t, http.MethodPost, "", "/api/v1/admin/calls/"+f.id["used"]+"/put-back", nil), "an administrator takes back any")
	_, err = f.db.Exec(`UPDATE call_records SET rejected_at = NOW(), rejected_by = 'ann@example.com', rejection_note = 'old' WHERE event_id = 'used'`)
	require.NoError(t, err)
	assert.True(t, mine("used").CanTakeBack)
	assert.Equal(t, 200, act("used", "put-back"))
	assert.Empty(t, page("used").RejectionNote)
	assert.Equal(t, 401, f.send(t, http.MethodPost, "", "/api/v1/portal/calls/x/put-back", nil))
}

func TestPage_SaysWhatARequestAsked_RealDB(t *testing.T) {
	f := newFixture(t)
	page := func(name string) (p Page) {
		require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/calls/"+f.id[name]+"/page", &p))
		return p
	}
	p := page("request")
	assert.Nil(t, p.Asked, "its method and path matched no operation when it ran")
	assert.Equal(t, callrecord.BlockedNoCatalog, p.Blocked)
	assert.Equal(t, []any{"Title of tool", 30}, []any{p.ToolTitle, p.RetentionDays})
	_, err := f.db.Exec(`UPDATE call_records SET operation_id = 'getForecast' WHERE kind IN ('api', 'graphql')`)
	require.NoError(t, err)
	assert.Equal(t, &Asked{OperationID: "getForecast", Method: "GET", Path: "/v1/forecast", Summary: "Get the weekly forecast"}, page("request").Asked)
	assert.Nil(t, page("graph").Asked, "a query of an API is not one operation")
	require.Equal(t, 200, f.get(t, "", "/api/v1/admin/calls/"+f.id["request"]+"/page", &p))
	assert.Nil(t, p.Asked, "nothing describes it to this reader")

	r := httptest.NewRequest(http.MethodGet, "/api/v1/portal/calls/"+f.id["request"]+"/page", http.NoBody)
	r.Header.Set("X-User", "ben")
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	assert.Equal(t, 404, w.Code, "another member learns nothing of it")
	assert.Contains(t, w.Body.String(), "This call is not here. A call that nothing came of is deleted after 30 days.")
}

// The page of a request has what it sent, which its person sees before they
// publish it; a list does not.
func TestPage_HasWhatARequestSent_RealDB(t *testing.T) {
	f := newFixture(t)
	_, err := f.db.Exec(`INSERT INTO audit_logs (id, timestamp, user_id, tool_name, parameters, success, created_date)
		VALUES ('request', NOW(), 'ann', 'api_invoke_endpoint', '{"query_params":{"week":"51","api_key":"k-51"}}', TRUE, CURRENT_DATE)`)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE call_records SET operation_id = 'getForecast', arguments_not_kept = FALSE WHERE event_id = 'request'`)
	require.NoError(t, err)
	var p Page
	require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/calls/"+f.id["request"]+"/page", &p))
	require.NotNil(t, p.Values)
	assert.Equal(t, map[string]any{"week": "51"}, p.Values.Query, "a credential is left out")
}
