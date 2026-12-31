//go:build integration

package runagain

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type world struct {
	t       *testing.T
	db      *sql.DB
	store   *scriptstore.Store
	mux     *http.ServeMux
	version *script.Version
	refusal string
	started []any
	who     string
}

func newWorld(t *testing.T) (w *world, scriptID, versionID string) {
	t.Helper()
	w = &world{t: t, db: testdb.New(t), mux: http.NewServeMux(), who: "jane@example.com"}
	w.store = scriptstore.New(w.db)
	w.version = &script.Version{Version: 3, Params: []script.Param{{Name: "region", Type: "string", Required: true}, {Name: "api_token", Type: "string"}}}
	Mount(w.mux, func(h http.Handler) http.Handler { return h }, Deps{
		DB: w.db, Who: func(*http.Request) string { return w.who }, Keep: 10 * 24 * time.Hour,
		Run: func(rw http.ResponseWriter, r *http.Request) (*script.Run, bool) {
			run, err := w.store.GetRun(r.Context(), r.PathValue("runID"))
			if err != nil {
				rw.WriteHeader(http.StatusNotFound)
				return nil, false
			}
			return run, true
		},
		Current: func(context.Context, string) (*script.Version, string, error) { return w.version, w.refusal, nil },
		Start: func(rw http.ResponseWriter, _ *http.Request, params map[string]any, of For) {
			w.started = []any{params, of.Event, of.Data}
			rw.WriteHeader(http.StatusAccepted)
		},
	})
	require.NoError(t, w.db.QueryRow(`INSERT INTO scripts (name, owner_email) VALUES ('sales', 'jane@example.com') RETURNING id::text`).Scan(&scriptID))
	require.NoError(t, w.db.QueryRow(`INSERT INTO script_versions (script_id, version) VALUES ($1, 1) RETURNING id::text`, scriptID).Scan(&versionID))
	return w, scriptID, versionID
}

func (w *world) do(method, path, body string, want int, into any) string {
	w.t.Helper()
	var in io.Reader = http.NoBody
	if body != "" {
		in = strings.NewReader(body)
	}
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/portal/scripts/"+path, in))
	require.Equal(w.t, want, rec.Code, rec.Body.String())
	if into != nil {
		require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), into))
	}
	return rec.Body.String()
}

func TestAgain_RealDB(t *testing.T) {
	w, id, version := newWorld(t)
	event := map[string]any{"id": "evt_1", "source": "shop", "payload": map[string]any{"n": 1.0}}
	run := &script.Run{
		ID: "r1", ScriptID: id, VersionID: version, Version: 1, Trigger: script.TriggerPortal, RequestedBy: "jane@example.com",
		Params: map[string]any{"region": "west", "api_token": "hush", "old": "x"}, Event: event,
	}
	require.NoError(t, w.store.Enqueue(t.Context(), run))
	kept, err := w.store.GetRun(t.Context(), "r1")
	require.NoError(t, err)
	assert.Equal(t, event, kept.Event, "a run that repeats another keeps its event")
	assert.Nil(t, kept.Data)

	var got Values
	raw := w.do("GET", id+"/runs/r1/again", "", 200, &got)
	assert.NotContains(t, raw, "hush")
	assert.Equal(t, []string{"api_token"}, got.Enter)
	assert.Equal(t, []string{"old"}, got.Gone)
	assert.Equal(t, [2]int{1, 3}, [2]int{got.RunVersion, got.Version})
	assert.Equal(t, &Event{Kind: "webhook", Source: "shop", ID: "evt_1"}, got.Event)

	raw = w.do("POST", id+"/runs/r1/again", "", 400, nil)
	assert.Contains(t, raw, "api_token")
	assert.NotContains(t, raw, "hush")
	w.do("POST", id+"/runs/r1/again", `{"values":{"region":"east"},"with_event":true}`, 202, nil)
	assert.Equal(t, []any{map[string]any{"region": "east"}, event, map[string]any(nil)}, w.started)
	w.version.Params = w.version.Params[:1]
	w.do("POST", id+"/runs/r1/again", "", 202, nil)
	assert.Equal(t, []any{map[string]any{"region": "west"}, map[string]any(nil), map[string]any(nil)}, w.started)

	w.refusal = "It is turned off."
	w.do("GET", id+"/runs/r1/again", "", 200, &got)
	assert.Equal(t, "It is turned off.", got.Refusal)
	assert.Contains(t, w.do("POST", id+"/runs/r1/again", "", 400, nil), "turned off")
	w.refusal = ""
	_, err = w.db.Exec(`UPDATE script_runs SET event = NULL, call = '{"tool":"trino_execute"}' WHERE id = 'r1'`)
	require.NoError(t, err)
	assert.Contains(t, w.do("POST", id+"/runs/r1/again", "", 400, nil), "cannot be repeated")
	w.do("GET", id+"/runs/none/again", "", 404, nil)
	w.do("POST", id+"/runs/r1/again", "{", 400, nil)
}

func TestMore_RealDB(t *testing.T) {
	w, id, version := newWorld(t)
	_, err := w.db.Exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, session_id, deleted_at)
		VALUES ('there', 'u', 'x', 'n', 'text/csv', 'b', 'k', 's', NULL), ('gone', 'u', 'x', 'n', 'text/csv', 'b', 'k', 's', NOW())`)
	require.NoError(t, err)
	_, err = w.db.Exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind, created_at, finished_at, error, failure_cause, outputs) VALUES
		('r1', $1, $2, 1, 'failed', 'portal', NOW() - INTERVAL '2 hours', '2026-12-14T07:00:00Z', 'boom', 'upstream', '[{"name":"a","asset_id":"there"},{"name":"b","asset_id":"gone"},{"name":"c","resource_id":"purged"}]'),
		('r2', $1, $2, 1, 'failed', 'portal', NOW(), NOW(), 'boom', 'script', '[]')`, id, version)
	require.NoError(t, err)
	var got More
	w.do("GET", id+"/runs/r1/more", "", 200, &got)
	assert.Equal(t, "A service did not respond.", got.Failure.Reason)
	assert.Equal(t, 10, got.KeptDays)
	assert.Equal(t, "2026-12-24T07:00:00Z", got.KeptUntil.Format(time.RFC3339))
	assert.Equal(t, [2]string{"r2", "failed"}, [2]string{got.NewestID, got.NewestStatus})
	assert.ElementsMatch(t, []string{"gone", "purged"}, got.GoneFiles)
	got = More{}
	w.do("GET", id+"/runs/r2/more", "", 200, &got)
	assert.Empty(t, got.NewestID)
}

func TestUsed_RealDB(t *testing.T) {
	w, id, version := newWorld(t)
	add := func(run, who, params string) {
		_, err := w.db.Exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind, requested_by, params, created_at)
			VALUES ($1, $2, $3, 1, 'succeeded', 'portal', $4, $5::jsonb, NOW() - ($6 || ' hours')::interval)`, run, id, version, who, params, run[1:])
		require.NoError(t, err)
	}
	add("r1", "jane@example.com", `{"region":"west","api_token":"hush"}`)
	add("r2", "Jane@example.com", `{"region":"east","day":"2026-12-01"}`)
	add("r3", "jane@example.com", `{"region":"west","day":""}`)
	add("r4", "sam@example.com", `{"region":"north"}`)
	var got Used
	w.do("GET", id+"/used-values", "", 200, &got)
	assert.Equal(t, map[string][]any{"region": {"west", "east"}, "day": {"2026-12-01"}}, got.Values)
	w.who = ""
	w.do("GET", id+"/used-values", "", 401, nil)
}
