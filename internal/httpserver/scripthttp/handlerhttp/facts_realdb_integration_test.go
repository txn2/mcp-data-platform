//go:build integration

package handlerhttp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/automation/handlerfacts"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Each handler of a connection has the version that a change of it is based on:
// a change of an older one is refused with who made the newer, and one that
// names none is saved.
func TestConnectionHandlers_VersionOfEach_RealDB(t *testing.T) {
	db := testdb.New(t)
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "limit", OwnerEmail: jane, Status: script.StatusActive, Enabled: true, Source: "def decide(call):\n    return platform.allow()\n", Tags: []string{}}
	require.NoError(t, scripts.Create(t.Context(), sc, script.Author{Email: jane}))
	mux := http.NewServeMux()
	New(Deps{
		Handlers: scripthandler.New(db, nil, scripts, nil), Scripts: scripts,
		Caller: func(r *http.Request) (scripthandler.Caller, bool) {
			return scripthandler.Caller{Email: r.Header.Get("X-User"), Admin: true}, true
		},
	}).Register(mux, func(next http.Handler) http.Handler { return next })
	do := func(user, method, path, based, body string) (int, map[string]any) {
		req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1/portal"+path, strings.NewReader(body))
		req.Header.Set("X-User", user)
		if based != "" {
			req = req.WithContext(basedon.With(req.Context(), based))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		out := map[string]any{}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
		return rec.Code, out
	}
	for _, name := range []string{"billing", "other"} {
		_, err := db.ExecContext(t.Context(), `INSERT INTO call_handlers (script_id, kind, connection, timeout_ms, on_failure) VALUES ($1, 'policy', $2, 2000, 'hold')`, sc.ID, name)
		require.NoError(t, err)
	}
	read := func() (id, version string) {
		code, out := do(jane, http.MethodGet, "/connections/billing/handlers", "", "")
		require.Equal(t, http.StatusOK, code, out)
		rows, _ := out["data"].([]any)
		require.Len(t, rows, 1)
		one, _ := rows[0].(map[string]any)
		id, _ = one["handler"].(string)
		version, _ = one["version"].(string)
		return id, version
	}
	id, first := read()
	require.NotEmpty(t, first)
	code, saved := do(bob, http.MethodPut, "/handlers/"+id, first, `{"timeout_ms":3000}`)
	require.Equal(t, http.StatusOK, code, saved)
	_, second := read()
	assert.Equal(t, saved["version"], second)
	assert.NotEqual(t, first, second)

	code, refused := do(jane, http.MethodPut, "/handlers/"+id, first, `{"timeout_ms":4000}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, []any{first, second, bob}, []any{refused["version"], refused["latest_version"], refused["changed_by"]})
	_, still := read()
	assert.Equal(t, second, still, "nothing was changed")
	code, _ = do(jane, http.MethodPut, "/handlers/"+id, "", `{"timeout_ms":4000}`)
	assert.Equal(t, http.StatusOK, code)
}

// A file is found by its reference only by somebody who can choose it.
func TestHandlerFile_RealDB(t *testing.T) {
	db := testdb.New(t)
	exec := func(stmt string, args ...any) {
		_, err := db.ExecContext(t.Context(), stmt, args...)
		require.NoError(t, err, stmt)
	}
	sc := &script.Script{Name: "refresh-prices", OwnerEmail: jane, Status: script.StatusActive, Enabled: true, Source: mainSource, Tags: []string{}}
	require.NoError(t, scriptstore.New(db).Create(t.Context(), sc, script.Author{Email: jane}))
	exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('a1', 'u1', $1, 'Prices', 'text/csv', 'b', 'k')`, jane)

	facts := &handlerfacts.Reader{DB: db}
	h := New(Deps{
		Handlers: &scripthandler.Service{Facts: facts, Data: scriptevents.NewStore(db)}, Scripts: scriptstore.New(db),
		Owned: func(_ http.ResponseWriter, r *http.Request) (string, string, bool) {
			return r.PathValue("id"), r.Header.Get("X-User"), true
		},
		Caller: func(r *http.Request) (scripthandler.Caller, bool) {
			return scripthandler.Caller{Email: r.Header.Get("X-User")}, true
		},
	})
	mux := http.NewServeMux()
	h.Register(mux, func(next http.Handler) http.Handler { return next })
	file := func(user, ref string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/scripts/"+sc.ID+"/handler-file?ref="+ref, http.NoBody)
		req.Header.Set("X-User", user)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	rec := file(jane, "mcp:asset:a1")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"name":"Prices"`)
	theirs, none := file(bob, "mcp:asset:a1"), file(bob, "mcp:asset:nothing")
	assert.Equal(t, http.StatusNotFound, theirs.Code)
	assert.Equal(t, none.Body.String(), theirs.Body.String(), "a file of somebody else answers as one that is not there")
	assert.False(t, strings.Contains(theirs.Body.String(), "Prices"))
}
