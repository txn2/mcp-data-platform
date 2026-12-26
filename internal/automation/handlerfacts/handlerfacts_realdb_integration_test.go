//go:build integration

package handlerfacts

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type world struct {
	t  *testing.T
	db *sql.DB
	sc *script.Script
}

func (w world) exec(stmt string, args ...any) {
	w.t.Helper()
	_, err := w.db.ExecContext(w.t.Context(), stmt, args...)
	require.NoError(w.t, err, stmt)
}

// add inserts a handler and answers its id.
func (w world) add(stmt string, args ...any) (id string) {
	w.t.Helper()
	require.NoError(w.t, w.db.QueryRowContext(w.t.Context(), stmt+" RETURNING id", append([]any{w.sc.ID}, args...)...).Scan(&id))
	return id
}

func (w world) run(status, trigger, more string, ago time.Duration, args ...any) string {
	w.t.Helper()
	id := uuid.NewString()
	column, value := "", ""
	if more != "" {
		column, value = ", "+more, ", $5"
	}
	all := append([]any{id, w.sc.ID, status, time.Now().Add(-ago)}, args...)
	w.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, trigger_kind, status, requested_by, created_at`+column+`)
		SELECT $1, $2::uuid, v.id, v.version, '`+trigger+`', $3, 'sam@example.com', $4::timestamptz`+value+` FROM script_versions v WHERE v.script_id = $2::uuid`, all...)
	return id
}

// Each handler knows its own runs and calls, whatever else the automation did,
// and a change is refused when somebody saved since, not when it only ran.
func TestFacts_RealDB(t *testing.T) {
	db := testdb.New(t)
	w := world{t: t, db: db, sc: &script.Script{
		Name: "refresh-prices", DisplayName: "Refresh prices", OwnerEmail: "sam@example.com", Status: script.StatusActive, Enabled: true,
		Source: "def main(run):\n    pass\n", Tags: []string{},
	}}
	require.NoError(t, scriptstore.New(db).Create(t.Context(), w.sc, script.Author{Email: "sam@example.com"}))
	w.exec(`INSERT INTO webhook_sources (name, enabled, auth, config, connection_name) VALUES ('supplier-prices', false, '{}', '{}', 'warehouse'),
		('form-prices', true, '{}', jsonb_build_object('input', 'form', 'form', jsonb_build_object('script_id', $1::text)), 'warehouse')`, w.sc.ID)

	schedule := w.add(`INSERT INTO script_schedules (script_id, cron_spec, timezone, params, created_by, updated_by) VALUES ($1, '0 7 * * *', 'UTC', '{}', 'sam@example.com', 'dana@example.com')`)
	idle := w.add(`INSERT INTO script_schedules (script_id, cron_spec, timezone, params) VALUES ($1, '0 8 * * *', 'UTC', '{}')`)
	hook := w.add(`INSERT INTO script_webhook_handlers (script_id, source, environment) VALUES ($1, 'supplier-prices', '')`)
	dev := w.add(`INSERT INTO script_webhook_handlers (script_id, source, environment) VALUES ($1, 'supplier-prices', 'dev')`)
	form := w.add(`INSERT INTO script_webhook_handlers (script_id, source, environment) VALUES ($1, 'form-prices', '')`)
	data := w.add(`INSERT INTO script_data_handlers (script_id, file_kind, file_id) VALUES ($1, 'resource', 'r1')`)
	endpoint := w.add(`INSERT INTO script_endpoints (script_id, name, methods, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit) VALUES ($1, 'prices', '{GET}', 'public', 10, 1, 1, 1, 1)`)
	policy := w.add(`INSERT INTO call_handlers (script_id, kind, connection, timeout_ms, on_failure) VALUES ($1, 'policy', 'billing', 2000, 'hold')`)
	watch := w.add(`INSERT INTO call_handlers (script_id, kind, connection, timeout_ms, on_failure) VALUES ($1, 'watch', 'billing', 2000, '')`)

	w.run("succeeded", "schedule", "schedule_id", time.Hour, schedule)
	last := w.run("failed", "schedule", "schedule_id", time.Minute, schedule)
	w.run("pending", "event", "event_source", time.Minute, "supplier-prices")
	w.run("skipped_backlog", "event", "event_source", time.Second, "supplier-prices")
	w.run("succeeded", "event", "event_source", time.Second, "another")
	w.run("succeeded", "data", "data_handlers", time.Second, "{"+data+"}")
	w.run("succeeded", "watch", "call_handler_id", time.Second, watch)
	w.run("succeeded", "tool", "", time.Second)
	for i, ago := range []time.Duration{time.Hour, 40 * 24 * time.Hour} {
		w.exec(`INSERT INTO audit_logs (id, timestamp, created_date, tool_name, success, event_kind, handlers) VALUES
			($1, $3::timestamptz, $3::timestamptz::date, 'endpoint:prices', true, 'endpoint_request', NULL),
			($2, $3::timestamptz, $3::timestamptz::date, 'shop_refund', true, 'mcp_tool_call', jsonb_build_array(jsonb_build_object('id', $4::text)))`,
			"e"+string(rune('0'+i)), "p"+string(rune('0'+i)), time.Now().Add(-ago).UTC(), policy)
	}

	r := Reader{DB: db}
	got, err := r.Read(t.Context(), schedule, idle, hook, dev, form, data, endpoint, policy, watch, uuid.NewString())
	require.NoError(t, err)
	require.Len(t, got, 9)
	assert.Equal(t, 2, got[schedule].Runs.Total)
	assert.Equal(t, last, got[schedule].Runs.Last.ID)
	assert.Equal(t, "failed", got[schedule].Runs.Last.Status)
	assert.Equal(t, "sam@example.com", got[schedule].CreatedBy)
	assert.Zero(t, got[idle].Runs.Total)
	assert.Nil(t, got[idle].Runs.Last)
	assert.Equal(t, 2, got[hook].Runs.Total)
	assert.Equal(t, &Source{Kind: "system", Waiting: 1, Skipped: 1}, got[hook].Source)
	assert.Zero(t, got[dev].Runs.Total, "another environment's events")
	assert.Equal(t, &Source{Kind: "form", Title: "Refresh prices", Enabled: true}, got[form].Source)
	assert.Equal(t, 1, got[data].Runs.Total)
	assert.Equal(t, 1, got[watch].Runs.Total)
	assert.Nil(t, got[endpoint].Runs)
	assert.Equal(t, 1, got[endpoint].Calls.Total, "of the last days only")
	assert.Equal(t, 1, got[policy].Calls.Total)
	assert.NotNil(t, got[policy].Calls.Last)

	assert.Nil(t, got[data].File, "there is no such file")

	w.exec(`INSERT INTO resources (id, scope, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email, path)
		VALUES ('r1', 'global', 'prices.csv', 'Prices', 'x', 'text/csv', 1, 'k', 'mcp://global/data/prices.csv', 'u-1', 'dana@example.com', 'finance')`)
	want := File{Kind: "resource", ID: "r1", Name: "prices.csv", Owner: "dana@example.com", Folder: "finance"}
	file, err := r.File(t.Context(), "resource", "r1")
	require.NoError(t, err)
	assert.Equal(t, &want, file)
	got, err = r.Read(t.Context(), data, schedule)
	require.NoError(t, err)
	assert.Equal(t, &want, got[data].File)
	w.exec(`UPDATE resources SET deleted_at = NOW() WHERE id = 'r1'`)
	file, err = r.File(t.Context(), "resource", "r1")
	require.ErrorIs(t, err, ErrNoFile, "it is in the trash")
	assert.Nil(t, file)

	versions, err := r.Versions(t.Context(), []string{schedule, policy, uuid.NewString()})
	require.NoError(t, err)
	assert.Equal(t, got[schedule].Version, versions[schedule], "the one that Read answers and Check compares")
	assert.Len(t, versions, 2)

	base := basedon.With(t.Context(), got[schedule].Version)
	require.NoError(t, r.Check(base, schedule))
	w.exec(`UPDATE script_schedules SET next_run_at = NOW(), last_fire_at = NOW(), missed_fires = 3, updated_at = NOW() WHERE id = $1`, schedule)
	require.NoError(t, r.Check(base, schedule), "it only ran")
	w.exec(`UPDATE script_schedules SET cron_spec = '0 9 * * *' WHERE id = $1`, schedule)
	var stale *basedon.StaleError
	require.ErrorAs(t, r.Check(base, schedule), &stale)
	assert.Equal(t, "dana@example.com", stale.By)
	require.NoError(t, r.Check(t.Context(), schedule), "a caller that names no version")
}
