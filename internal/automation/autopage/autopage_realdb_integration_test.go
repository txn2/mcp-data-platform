//go:build integration

package autopage

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/automation/autolist"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const jane = "jane@example.com"

type world struct {
	t   *testing.T
	db  *sql.DB
	mux *http.ServeMux
	who *autolist.Caller
	id  string
}

func newWorld(t *testing.T, source string) *world {
	t.Helper()
	w := &world{t: t, db: testdb.New(t), mux: http.NewServeMux(), who: &autolist.Caller{Email: jane}}
	Mount(w.mux, func(h http.Handler) http.Handler { return h }, Deps{
		DB: w.db, Caller: func(*http.Request) *autolist.Caller { return w.who },
		Reach: func(_ context.Context, roles []string) []connreach.Connection {
			open := []connreach.Connection{{Name: "store", Kind: "postgres"}}
			if roles == nil {
				open = append(open, connreach.Connection{Name: "warehouse", Kind: "trino", Description: "All sales"})
			}
			return open
		},
	})
	require.NoError(t, w.db.QueryRow(`INSERT INTO scripts (name, owner_email, source_code, version) VALUES ('sales', $1, $2, 2) RETURNING id::text`, jane, source).Scan(&w.id))
	w.exec(`INSERT INTO script_versions (script_id, version, author_roles) VALUES ($1, 2, '{analyst}')`, w.id)
	return w
}

func (w *world) exec(stmt string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(stmt, args...)
	require.NoError(w.t, err)
}

func (w *world) get(path string, want int, into any) {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/scripts/"+w.id+path, http.NoBody))
	require.Equal(w.t, want, rec.Code, rec.Body.String())
	if into != nil {
		require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), into))
	}
}

func TestOverview_RealDB(t *testing.T) {
	w := newWorld(t, `def main():
    a = platform.query("SELECT 1", connection = "warehouse", purpose = "x")
    b = platform.query("SELECT 1", connection = "store", purpose = "x")
    c = platform.query("SELECT 1", connection = "gone", purpose = "x")
    return a, b, c
`)
	run := func(id, status, ago string) {
		w.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind, created_at, finished_at, metrics)
			SELECT $1, $2::uuid, v.id, 2, $3, 'portal', NOW() - $4::interval, NOW() - $4::interval, '{"duration_ms": 4000}' FROM script_versions v WHERE v.script_id = $2::uuid`, id, w.id, status, ago)
	}
	run("r1", "succeeded", "3 hours")
	run("r2", "failed", "2 hours")
	run("r3", "failed", "1 hour")
	w.exec(`INSERT INTO users (email, source, last_seen_at) VALUES ($1, 'x', NOW())`, jane)

	var got Overview
	w.get("/overview", http.StatusOK, &got)
	assert.Equal(t, 2, got.FailedInRow)
	assert.NotNil(t, got.LastWorkedAt)
	assert.EqualValues(t, 4000, *got.UsualMS)
	assert.Equal(t, []Connection{{Name: "gone", Problem: "missing"}, {Name: "store", Kind: "postgres"}, {Name: "warehouse", Kind: "trino", Problem: "no_access"}}, got.Connections)
	require.NotNil(t, got.OwnerKnown)
	assert.True(t, *got.OwnerKnown)
	assert.NotNil(t, got.OwnerSignedInAt)

	w.who.Email = "sam@example.com"
	var theirs Overview
	w.get("/overview", http.StatusOK, &theirs)
	assert.Nil(t, theirs.OwnerSignedInAt, "when the owner was here is for the owner and administrators")
	assert.Nil(t, theirs.OwnerKnown)

	w.exec(`UPDATE scripts SET library = TRUE WHERE id = $1`, w.id)
	w.exec(`INSERT INTO scripts (name, owner_email, library_loads) VALUES ('a', 'x', '{sales@1}'), ('b', 'x', '{sales@2,other@1}')`)
	w.get("/overview", http.StatusOK, &theirs)
	assert.Equal(t, 2, theirs.UsedBy)
	assert.Equal(t, 1, theirs.Behind)

	w.id = "3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"
	w.get("/overview", http.StatusNotFound, nil)
	w.id = "nothing"
	w.get("/overview", http.StatusNotFound, nil)
	w.who = nil
	w.get("/overview", http.StatusUnauthorized, nil)
}

func TestFiles_RealDB(t *testing.T) {
	w := newWorld(t, "")
	asset := func(id, name, owner, deleted string) {
		w.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, session_id, deleted_at)
			VALUES ($1, 'u', $3, $2, 'text/csv', 'b', $1, 's', NULLIF($4, '')::timestamptz)`, id, name, owner, deleted)
	}
	asset("one", "Sales by store.csv", jane, "")
	asset("two", "Prices.csv", "sam@example.com", "")
	asset("old", "Old.csv", jane, "2026-01-01")
	wrote := func(kind, id, script, ago string, times int) {
		w.exec(`INSERT INTO content_producers (target_kind, target_id, producer_kind, producer_id, producer_label, created, first_write_at, last_write_at, write_count, last_version)
			VALUES ($1, $2, 'script', $3, '', TRUE, NOW() - INTERVAL '9 days', NOW() - $4::interval, $5, $5)`, kind, id, script, ago, times)
	}
	wrote("asset", "one", w.id, "1 hour", 41)
	wrote("asset", "two", w.id, "2 hours", 2)
	wrote("asset", "old", w.id, "3 hours", 1)
	wrote("resource", "purged", w.id, "4 hours", 1)
	wrote("asset", "elsewhere", "another", "1 hour", 1)

	var all FileList
	w.get("/files/list", http.StatusOK, &all)
	require.Len(t, all.Items, 4)
	assert.Equal(t, "Sales by store.csv", all.Items[0].Name)
	assert.Equal(t, "text/csv", all.Items[0].ContentType)
	assert.Equal(t, 41, all.Items[0].Times)
	assert.True(t, all.Items[1].Others)
	assert.True(t, all.Items[2].Deleted)
	assert.True(t, all.Items[3].Deleted)
	for query, want := range map[string]int{"f.kind=asset": 2, "f.kind=deleted": 2, "f.kind=others": 1, "q=sales": 1, "q=sam@": 1, "sort=-times&f.kind=resource": 0} {
		w.get("/files/list?"+query, http.StatusOK, &all)
		assert.Equal(t, want, all.Total, query)
	}
	var over Overview
	w.get("/overview", http.StatusOK, &over)
	assert.Len(t, over.Files, 3)
	assert.Equal(t, 4, over.FileCount)
	w.get("/files/list?f.kind=x", http.StatusBadRequest, nil)

	w.who.Email = "sam@example.com"
	w.get("/files/list", http.StatusNotFound, nil)
	w.get("/overview", http.StatusOK, &over)
	var raw map[string]any
	w.get("/overview", http.StatusOK, &raw)
	assert.NotContains(t, raw, "files")
	assert.NotContains(t, raw, "file_count")
}
