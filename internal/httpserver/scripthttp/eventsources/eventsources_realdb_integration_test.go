//go:build integration

package eventsources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epsubmit"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type targets struct{}

func (targets) TargetFor(connection string) (whtable.Target, error) {
	return whtable.Target{Connection: connection, Catalog: "scratch", Schema: "hooks"}, nil
}

// An administrator chooses from every source, an owner from the forms whose
// automations they own, and nobody learns of the others from a number, a
// filter or the last event.
func TestSources_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := scriptstore.New(db)
	form := func(name, title, owner string) string {
		sc := &script.Script{Name: name, DisplayName: title, OwnerEmail: owner, Status: script.StatusActive, Enabled: true, Source: "def main(run):\n    pass\n", Tags: []string{}}
		require.NoError(t, store.Create(t.Context(), sc, script.Author{Email: owner}))
		return sc.ID
	}
	exec := func(stmt string, args ...any) {
		_, err := db.ExecContext(t.Context(), stmt, args...)
		require.NoError(t, err, stmt)
	}
	hours, visit := form("holiday-hours", "Holiday opening hours", "dana@example.com"), form("store-visit", "Store visit report", "sam@example.com")
	exec(`INSERT INTO webhook_sources (name, enabled, auth, config, connection_name) VALUES
		('new-orders', true, '{}', '{}', 'warehouse'), ('old-till', false, '{}', '{}', 'warehouse'), ('invoice-inbox', true, '{}', '{"input": "imap"}', 'warehouse'),
		('orders-table', true, '{}', '{"input": "postgres"}', 'warehouse'),
		('form-holiday-hours', true, '{}', jsonb_build_object('input', 'form', 'form', jsonb_build_object('script_id', $1::text)), 'warehouse'),
		('form-store-visit', true, '{}', jsonb_build_object('input', 'form', 'form', jsonb_build_object('script_id', $2::text)), 'warehouse')`, hours, visit)
	exec(`INSERT INTO webhook_windows (source, window_start, window_seconds, generation, last_segment_at, events, raw_events) VALUES
		('new-orders', NOW() - INTERVAL '2 hours', 3600, 1, NOW() - INTERVAL '1 hour', 0, 40), ('new-orders', NOW() - INTERVAL '3 days', 3600, 1, NOW() - INTERVAL '3 days', 10, 12),
		('new-orders', NOW() - INTERVAL '8 days', 3600, 1, NOW() - INTERVAL '8 days', 900, 900), ('old-till', NOW() - INTERVAL '40 days', 3600, 1, NOW() - INTERVAL '40 days', 5, 0),
		('form-holiday-hours', NOW() - INTERVAL '1 hour', 3600, 1, NOW(), 0, 3)`)
	exec(`INSERT INTO script_webhook_handlers (script_id, source, environment) VALUES ($1, 'new-orders', ''), ($1, 'new-orders', 'dev'), ($2, 'old-till', '')`, hours, visit)

	email, admin, sql := "dana@example.com", false, ""
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, Deps{
		DB: db, Caller: func(*http.Request) (string, bool) { return email, admin },
		Owned: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			return r.PathValue("id"), email, true
		},
		Events: &epsubmit.Reader{Sources: whsource.NewStore(db, nil), Tables: targets{}, Query: func(_ context.Context, _, q string) ([]map[string]any, error) {
			sql = q
			return []map[string]any{{"event_id": "e1", "payload": `{"a": 1}`, "size": 8}}, nil
		}},
	})
	get := func(path string, into any) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/scripts/"+hours+"/event-sources/"+path, http.NoBody))
		if w.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), into))
		}
		return w.Code
	}
	var l List
	require.Equal(t, http.StatusOK, get("list", &l))
	require.Len(t, l.Items, 1)
	assert.Equal(t, 1, l.All)
	assert.Len(t, l.Filters["kind"], 1)
	assert.Equal(t, "Holiday opening hours", l.Items[0].Title)
	assert.Equal(t, "form", l.Items[0].Kind)
	assert.Equal(t, 3, l.Items[0].Events)
	var event epsubmit.Event
	require.Equal(t, http.StatusOK, get("form-holiday-hours/last", &event))
	assert.Equal(t, map[string]any{"a": float64(1)}, event.Event["payload"])
	assert.Contains(t, sql, `"scratch"."hooks"`)
	sql = ""
	for _, other := range []string{"new-orders", "form-store-visit", "nothing"} {
		assert.Equal(t, http.StatusNotFound, get(other+"/last", &event), other)
	}
	assert.Empty(t, sql, "nothing was read")

	admin = true
	for query, want := range map[string][]string{
		"list?sort=name":           {"form-holiday-hours", "invoice-inbox", "new-orders", "old-till", "orders-table", "form-store-visit"},
		"list?sort=-events":        {"new-orders", "form-holiday-hours"},
		"list?sort=-last":          {"form-holiday-hours", "new-orders", "old-till"},
		"list?q=visit+report":      {"form-store-visit"},
		"list?f.kind=mailbox":      {"invoice-inbox"},
		"list?f.kind=database":     {"orders-table"},
		"list?f.kind=system":       {"new-orders", "old-till"},
		"list?f.on=no":             {"old-till"},
		"list?q=orders&per_page=1": {"orders-table"}, // its name starts with the word
	} {
		l = List{}
		require.Equal(t, http.StatusOK, get(query, &l), query)
		names := []string{}
		for _, s := range l.Items {
			names = append(names, s.Name)
		}
		assert.Equal(t, want, names[:min(len(want), len(names))], query)
		assert.Equal(t, 6, l.All, query)
	}
	l = List{}
	get("list?q=new-orders", &l)
	assert.Equal(t, 52, l.Items[0].Events)
	assert.Equal(t, []string{"", "dev"}, l.Items[0].Used)
	assert.Equal(t, http.StatusNotFound, get("invoice-inbox/last", &event), "no event yet")
	assert.Equal(t, http.StatusBadRequest, get("list?f.kind=x&sort=nothing", &l))
}
