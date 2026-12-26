//go:build integration

package sessionlist

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	auditpg "github.com/txn2/mcp-data-platform/pkg/audit/postgres"
)

const (
	annAgent  = "dps_00000000000000000000000000000001"
	annPortal = "dpp_00000000000000000000000000000002"
	annScript = "dpx_00000000000000000000000000000003"
	annBare   = "0123456789abcdef"
	benAgent  = "dps_00000000000000000000000000000009"
)

// titles are the tools there are now. s3_list is no longer one of them.
var titles = toollist.Titles{"platform_info": "Start here", "trino_query": "Run a query", "search": "Look around"}

type fixture struct {
	db  *sql.DB
	mux *http.ServeMux
}

func (f fixture) get(t *testing.T, user, path string, into any) int {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, http.NoBody)
	r.Header.Set("X-User", user)
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	if w.Code == http.StatusOK && into != nil {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	_, err := db.Exec(q, args...)
	require.NoError(t, err)
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := testdb.New(t)
	store := auditpg.New(db, auditpg.Config{RetentionDays: 90})
	now := time.Now().UTC()
	exec(t, db, `UPDATE audit_sessions_fill SET kept_from = NOW() - INTERVAL '30 days'`)
	exec(t, db, `INSERT INTO users (email, first_name, last_name) VALUES ('ann@example.com', 'Annette', 'Rivers')`)
	exec(t, db, `INSERT INTO scripts (id, name, owner_email) VALUES ('8c1f0b7a-d1e2-4b6c-9a53-e2f7c6d4b8a1', 'nightly-report', 'ann@example.com')`)
	exec(t, db, `INSERT INTO script_versions (id, script_id, version, source_code, status) VALUES ('8c1f0b7a-d1e2-4b6c-9a53-e2f7c6d4b8a2', '8c1f0b7a-d1e2-4b6c-9a53-e2f7c6d4b8a1', 4, 'x', 'applied')`)
	exec(t, db, `INSERT INTO script_runs (id, script_id, script_version_id, version, status)
		VALUES ($1, '8c1f0b7a-d1e2-4b6c-9a53-e2f7c6d4b8a1', '8c1f0b7a-d1e2-4b6c-9a53-e2f7c6d4b8a2', 4, 'running')`, annScript)
	n := 0
	log := func(session, user, tool, purpose string, ago time.Duration, ok bool, site ...string) {
		n++
		msg := ""
		if !ok {
			msg = "relation missing_table does not exist"
		}
		require.NoError(t, store.Log(context.Background(), audit.Event{
			ID: fmt.Sprintf("evt-%02d", n), Timestamp: now.Add(-ago), SessionID: session, UserID: user, UserEmail: user + "@example.com",
			Persona: "analyst", ToolName: tool, Purpose: purpose, Success: ok, ErrorMessage: msg, Connection: "warehouse", CallSite: site, DurationMS: 12,
		}))
	}
	log(annAgent, "ann", "platform_info", "", 50*time.Hour, true)
	log(annAgent, "ann", "trino_query", "Returns by store in 50% of cases", 49*time.Hour, true)
	log(annAgent, "ann", "trino_query", "Try again", 48*time.Hour, false)
	log(annPortal, "ann", "search", "", 30*time.Minute, true)
	log(annScript, "ann", "trino_query", "", 10*time.Minute, true, "3:1", "14:5")
	log(annBare, "ann", "s3_list", "", 20*24*time.Hour, true)
	log(benAgent, "ben", "trino_query", "Salaries of the board", time.Hour, false)
	exec(t, db, `INSERT INTO call_records (event_id, kind, tool_name) VALUES ('evt-02', 'sql', 'trino_query')`)
	exec(t, db, `INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key, session_id, deleted_at) VALUES
		('ast-1', 'ann', 'Returns', 'text/csv', 'b', 'k1', $1, NULL), ('ast-2', 'ann', 'Old returns', 'text/csv', 'b', 'k2', $1, NOW())`, annAgent)
	exec(t, db, `INSERT INTO memory_records (id, created_by, persona, dimension, content, category, confidence, source, metadata, status)
		VALUES ('ins-1', 'ann', 'analyst', 'knowledge', 'Returns are net', 'data_quality', 'high', 'agent', jsonb_build_object('session_id', $1::text), 'active')`, annBare)

	mux := http.NewServeMux()
	open := func(h http.Handler) http.Handler { return h }
	Mount(mux, Deps{
		DB: db, Wrap: open, AdminWrap: open, RetentionDays: 90, Filled: store.SessionsFilled,
		Titles: func(context.Context) toollist.Titles { return titles },
		Caller: func(r *http.Request) string { return r.Header.Get("X-User") },
	})
	return fixture{db, mux}
}

func ids(l List) []string {
	out := []string{}
	for _, it := range l.Items {
		out = append(out, it.ID)
	}
	return out
}

func count(values []listquery.Value, v string) int {
	for _, x := range values {
		if x.Value == v {
			return x.Count
		}
	}
	return 0
}

func TestList_AnswersWhatThePageShows_RealDB(t *testing.T) {
	f := newFixture(t)
	var l List
	require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/sessions/list", &l))
	require.Equal(t, []string{annScript, annPortal, annAgent, annBare}, ids(l))
	assert.Equal(t, 90, l.RetentionDays)
	assert.True(t, l.Filling)
	assert.Equal(t, 4, l.Total)
	assert.Equal(t, Item{
		ID: annAgent, Title: "Returns by store in 50% of cases", TitleFrom: FromPurpose, Kind: "agent", Person: "ann@example.com", Persona: "analyst",
		StartedAt: l.Items[2].StartedAt, LastActiveAt: l.Items[2].LastActiveAt, Calls: 3, Failed: 1, Assets: 1,
	}, l.Items[2])
	assert.Equal(t, "nightly-report", l.Items[0].Title)
	assert.Equal(t, FromScript, l.Items[0].TitleFrom)
	assert.True(t, l.Items[0].Running)
	assert.Equal(t, []string{"Tried the tool “Look around”", FromPortal}, []string{l.Items[1].Title, l.Items[1].TitleFrom})
	assert.Equal(t, []string{"Began with “S3 List”, no purpose given", FromTool}, []string{l.Items[3].Title, l.Items[3].TitleFrom})
	assert.Equal(t, 1, l.Items[3].Insights)

	assert.Equal(t, 1, count(l.Filters["at"], "1h")-1, "two in the last hour")
	assert.Equal(t, 3, count(l.Filters["at"], "7d"))
	assert.Equal(t, 1, count(l.Filters["failed"], yes))
	assert.Equal(t, 2, count(l.Filters["saved"], yes), "an insight counts as an asset does")
	for _, k := range []string{"agent", "portal", "script", "transport"} {
		assert.Equal(t, 1, count(l.Filters["kind"], k), k)
	}
}

func TestList_Narrows_RealDB(t *testing.T) {
	f := newFixture(t)
	for path, want := range map[string][]string{
		"?q=RETURNS+store":             {annAgent},
		"?q=50%25":                     {annAgent},
		"?q=" + annBare:                {annBare},
		"?q=nightly":                   {annScript},
		"?q=look+AROUND":               {annPortal},
		"?q=tried+tool":                {annPortal},
		"?q=no+purpose+s3+list":        {annBare},
		"?q=start+here":                {},
		"?q=platform_info":             {},
		"?q=run+query":                 {},
		"?f.failed=yes":                {annAgent},
		"?f.saved=yes&sort=-saved":     {annAgent, annBare},
		"?f.kind=script&f.kind=portal": {annScript, annPortal},
		"?f.at=24h":                    {annScript, annPortal},
		"?sort=-calls&per_page=1":      {annAgent},
		"?q=salaries":                  {},
		"?q=ben":                       {},
	} {
		var l List
		require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/sessions/list"+path, &l), path)
		assert.Equal(t, want, ids(l), path)
	}
	assert.Equal(t, 400, f.get(t, "ann", "/api/v1/portal/sessions/list?f.person=ben@example.com", nil), "nobody filters their own list by person")
	assert.Equal(t, 400, f.get(t, "ann", "/api/v1/portal/sessions/list?f.failed=no", nil))
	assert.Equal(t, 401, f.get(t, "", "/api/v1/portal/sessions/list", nil))
}

func TestList_AdministratorsSeeEveryone_RealDB(t *testing.T) {
	f := newFixture(t)
	var l List
	require.Equal(t, 200, f.get(t, "", "/api/v1/admin/sessions/list?q=annette", &l))
	assert.Equal(t, 4, l.Total, "found by the person's name")
	assert.Equal(t, 5, l.All)
	require.Equal(t, 200, f.get(t, "", "/api/v1/admin/sessions/list?sort=-person&per_page=1", &l))
	assert.Equal(t, "ben@example.com", l.Items[0].Person, "Annette stands before the address of somebody without a name")
	exec(t, f.db, `UPDATE users SET first_name = 'Zoe' WHERE email = 'ann@example.com'`)
	require.Equal(t, 200, f.get(t, "", "/api/v1/admin/sessions/list?sort=-person&per_page=1", &l))
	assert.Equal(t, "ann@example.com", l.Items[0].Person, "people are sorted by the name shown")
	require.Equal(t, 200, f.get(t, "", "/api/v1/admin/sessions/list?f.person=ben@example.com", &l))
	assert.Equal(t, []string{benAgent}, ids(l))
	assert.Equal(t, 4, count(l.Filters["person"], "ann@example.com"))
}

// Somebody else's list, numbers, page and steps say nothing of a session.
func TestSession_IsItsPersonsAlone_RealDB(t *testing.T) {
	f := newFixture(t)
	var l List
	require.Equal(t, 200, f.get(t, "ben", "/api/v1/portal/sessions/list", &l))
	assert.Equal(t, []string{benAgent}, ids(l))
	assert.Equal(t, 1, l.All)
	assert.Equal(t, 1, count(l.Filters["failed"], yes))
	for _, sub := range []string{"/page", "/steps", "/steps?q=returns"} {
		assert.Equal(t, 404, f.get(t, "ben", "/api/v1/portal/sessions/"+annAgent+sub, nil), sub)
		assert.Equal(t, 404, f.get(t, "ben", "/api/v1/portal/sessions/dps_never"+sub, nil), sub)
		assert.Equal(t, 200, f.get(t, "", "/api/v1/admin/sessions/"+annAgent+sub, nil), sub)
	}
}

func TestPage_SaysWhatTheSessionLeft_RealDB(t *testing.T) {
	f := newFixture(t)
	var p Page
	require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/sessions/"+annAgent+"/page", &p))
	assert.Equal(t, "Returns by store in 50% of cases", p.Title)
	assert.Equal(t, []int{3, 1}, []int{p.Calls, p.Failed})
	require.Len(t, p.SavedAssets, 2)
	assert.ElementsMatch(t, []bool{true, false}, []bool{p.SavedAssets[0].DeletedAt == nil, p.SavedAssets[1].DeletedAt == nil})
	assert.Nil(t, p.Script)
	p = Page{}
	require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/sessions/"+annScript+"/page", &p))
	require.NotNil(t, p.Script)
	assert.Equal(t, 4, p.Script.Version)
	title, err := Title(context.Background(), f.db, titles, annScript)
	require.NoError(t, err)
	assert.Equal(t, "nightly-report", title)
	title, err = Title(context.Background(), f.db, titles, "dps_never")
	require.NoError(t, err)
	assert.Empty(t, title)
	assert.True(t, p.Running)
	p = Page{}
	require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/sessions/"+annBare+"/page", &p))
	assert.Equal(t, []string{"Began with “S3 List”, no purpose given", FromTool}, []string{p.Title, p.TitleFrom})
	require.Len(t, p.SavedInsights, 1)
	assert.Equal(t, "Returns are net", p.SavedInsights[0].Text)
}

func TestSteps_SearchAndFailures_RealDB(t *testing.T) {
	f := newFixture(t)
	var s Steps
	base := "/api/v1/portal/sessions/" + annAgent + "/steps"
	require.Equal(t, 200, f.get(t, "ann", base, &s))
	require.Len(t, s.Items, 3)
	assert.Equal(t, "platform_info", s.Items[0].Tool)
	assert.Equal(t, "Start here", s.Items[0].ToolTitle)
	assert.NotEmpty(t, s.Items[1].CallID)
	assert.True(t, s.Items[2].Failed)
	assert.Equal(t, 1, count(s.Filters["failed"], yes))
	require.Equal(t, 200, f.get(t, "ann", base+"?q=missing_table", &s))
	assert.Equal(t, 1, s.Total)
	require.Equal(t, 200, f.get(t, "ann", base+"?q=run+query", &s))
	assert.Equal(t, 2, s.Total, "found by the title of the tool")
	require.Equal(t, 200, f.get(t, "ann", base+"?f.failed=yes", &s))
	assert.Equal(t, []int{1, 3}, []int{s.Total, s.All})
	require.Equal(t, 200, f.get(t, "ann", base+"?q=nothing-like-it", &s))
	assert.Empty(t, s.Items)
	require.Equal(t, 200, f.get(t, "ann", "/api/v1/portal/sessions/"+annScript+"/steps", &s))
	assert.Equal(t, 14, s.Items[0].Line)
}

func TestRealDB_LineOf(t *testing.T) {
	assert.Equal(t, 0, lineOf(nil))
	assert.Equal(t, 0, lineOf([]string{"x:1"}))
	assert.Equal(t, 7, lineOf([]string{"2:1", "7:3"}))
}

// A database that does not answer is told in a sentence of ours, never in its
// own words; nobody signed in is told so before anything is read.
func TestSessions_WhenTheDatabaseFails_RealDB(t *testing.T) {
	f := newFixture(t)
	told := func(table string, paths ...string) {
		t.Helper()
		exec(t, f.db, `ALTER TABLE `+table+` RENAME TO away`)
		defer exec(t, f.db, `ALTER TABLE away RENAME TO `+table)
		for _, path := range paths {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/portal/sessions/"+path, http.NoBody)
			r.Header.Set("X-User", "ann")
			w := httptest.NewRecorder()
			f.mux.ServeHTTP(w, r)
			assert.Equal(t, http.StatusInternalServerError, w.Code, table+" "+path)
			assert.Contains(t, w.Body.String(), "could not be read", table+" "+path)
			assert.NotContains(t, w.Body.String(), table, path)
		}
	}
	told("portal_assets", "list", annAgent+"/page")
	told("script_runs", "list", annScript+"/page")
	told("call_records", annAgent+"/steps")
	told("audit_logs", annAgent+"/page", annAgent+"/steps")
	assert.Equal(t, http.StatusOK, f.get(t, "ann", "/api/v1/portal/sessions/"+annAgent+"/page", nil))
	for _, path := range []string{"list", annAgent + "/page", annAgent + "/steps"} {
		assert.Equal(t, http.StatusUnauthorized, f.get(t, "", "/api/v1/portal/sessions/"+path, nil), path)
	}
}

func TestTitle_RealDB(t *testing.T) {
	f := newFixture(t)
	for id, want := range map[string]string{
		annAgent: "Returns by store in 50% of cases", annScript: "nightly-report", annPortal: "Tried the tool “Look around”", annBare: "Began with “S3 List”, no purpose given", "dps_never": "",
	} {
		got, err := Title(context.Background(), f.db, titles, id)
		require.NoError(t, err)
		assert.Equal(t, want, got, id)
	}
}
