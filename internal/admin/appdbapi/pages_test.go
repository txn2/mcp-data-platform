package appdbapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

func locked() error {
	return &postgres.FailedError{
		Code: postgres.CodeStatementFailed, Summary: "SQLSTATE 55P03",
		Statement: &postgres.StatementError{SQLState: "55P03", Message: "canceling statement due to lock timeout"},
	}
}

// A command in the background is answered at once, ends after the request did
// and is recorded under the id that was answered, with why it was not done and
// without what the database said.
func TestMaintenance_Background(t *testing.T) {
	r := newRig(t, &kit{maintErr: locked()}, &store{})
	rec, body := r.do(http.MethodPost, shopBase+"/maintenance", `{"command":"vacuum","table":"orders","background":true}`)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.Equal(t, `VACUUM (ANALYZE) "orders"`, body["statement"])
	assert.InDelta(t, 600, body["stops_after_seconds"], 0)
	var ev middleware.AuditEvent
	require.Eventually(t, func() bool {
		var ok bool
		ev, ok = r.audit.last()
		return ok
	}, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, body["id"], ev.ID)
	assert.False(t, ev.Success)
	assert.Equal(t, map[string]any{"connection": "shop", "command": "vacuum", "table": "orders", "reason": "table_in_use"}, ev.Parameters)
	assert.NotContains(t, ev.ErrorMessage, "canceling")

	rec, _ = r.do(http.MethodPost, shopBase+"/maintenance", `{"command":"vacuum_full","background":true}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "what cannot run is refused, not started")
}

func TestMaintenance_SaysWhyNot(t *testing.T) {
	r := newRig(t, &kit{maintErr: locked()}, &store{})
	rec, body := r.do(http.MethodPost, shopBase+"/maintenance", `{"command":"vacuum"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "table_in_use", body["reason"])
	assert.Contains(t, body["said"], "canceling statement due to lock timeout")
}

func TestMaintenanceDone(t *testing.T) {
	r := newRig(t, &kit{}, &store{})
	runs := sqlmock.NewRows([]string{"id", "at", "by", "command", "table", "ok", "ms", "reason", "said"})
	r.mock.ExpectQuery("FROM audit_logs").WithArgs("shop", toolMaintenance, 50).WillReturnRows(
		runs.AddRow("a", time.Now(), "admin@example.com", "analyze", "", true, 20, "", "").AddRow("b", time.Now(), "admin@example.com", "vacuum", "orders", false, 20, "", "postgres: statement failed with SQLSTATE 23505"))
	rec, body := r.do(http.MethodGet, shopBase+"/maintenance", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	items, _ := body["items"].([]any)
	require.Len(t, items, 2)
	failed, _ := items[1].(map[string]any)
	assert.Equal(t, "failed", failed["reason"], "one recorded before the reason was")
	assert.Contains(t, failed["said"], "23505")
	assert.NotContains(t, items[0], "said")
	assert.Equal(t, true, body["running_known"])
	running, _ := body["running"].([]any)
	require.NotEmpty(t, running)
	first, _ := running[0].(map[string]any)
	assert.Equal(t, true, first["may_stop"])

	r = newRig(t, &kit{queryErr: locked()}, &store{})
	r.mock.ExpectQuery("FROM audit_logs").WillReturnRows(sqlmock.NewRows([]string{"id", "at", "by", "command", "table", "ok", "ms", "reason", "said"}))
	rec, body = r.do(http.MethodGet, shopBase+"/maintenance", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, false, body["running_known"])
}

func TestCatalogRoutes(t *testing.T) {
	r := newRig(t, &kit{}, &store{})
	rec, body := r.do(http.MethodGet, shopBase+"/tables/list?q=ord&sort=-size", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.InDelta(t, 1, body["total"], 0)
	assert.InDelta(t, 2, body["all"], 0)

	rec, body = r.do(http.MethodGet, shopBase+"/names?q=ord", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, false, body["more"])
	assert.Len(t, body["items"], 1)

	r.mock.ExpectQuery("FROM held h").WithArgs("shop").WillReturnRows(sqlmock.NewRows([]string{"schema", "n", "id", "name", "envs"}).
		AddRow("public", 8, "app_1", "store-app", "{prod}").AddRow("store_dev", 8, "app_1", "store-app", "{dev,test}").AddRow("old", 4, "", "", "{}"))
	rec, body = r.do(http.MethodGet, shopBase+"/schemas", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	items, _ := body["items"].([]any)
	assert.Equal(t, []any{
		map[string]any{"name": "old", "exists": false, "tables": 0.0, "migrations": 4.0, "application": nil},
		map[string]any{"name": "public", "exists": true, "tables": 2.0, "migrations": 8.0, "application": map[string]any{"id": "app_1", "name": "store-app", "environments": []any{"prod"}}},
		map[string]any{"name": "store_dev", "exists": false, "tables": 0.0, "migrations": 8.0, "application": map[string]any{"id": "app_1", "name": "store-app", "environments": []any{"dev", "test"}}},
	}, items)

	for _, bad := range []string{"/tables/list?sort=color", "/names?tz=nowhere", "/health/days?days=0", "/health/days?tz=nowhere"} {
		rec, _ = r.do(http.MethodGet, shopBase+bad, "")
		assert.Equal(t, http.StatusBadRequest, rec.Code, bad)
	}
	down := newRig(t, &kit{queryErr: &postgres.FailedError{Code: postgres.CodeUnavailable, Summary: "unreachable"}}, &store{})
	for _, path := range []string{"/tables/list", "/names", "/schemas"} {
		rec, _ = down.do(http.MethodGet, shopBase+path, "")
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code, path)
	}
}

func TestDays(t *testing.T) {
	r := newRig(t, &kit{}, &store{})
	cols := []string{"day", "size", "idle", "longest", "dead", "table", "connections", "n"}
	r.mock.ExpectQuery("FROM appdb_health_samples").WithArgs("shop", sqlmock.AnyArg(), "Europe/Berlin").
		WillReturnRows(sqlmock.NewRows(cols).AddRow("2026-12-22", 5, 2, 840.0, 31.0, "public.sessions", 84, 288))
	rec, body := r.do(http.MethodGet, shopBase+"/health/days?days=7&tz=Europe/Berlin", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, body["days"], 1)
}
