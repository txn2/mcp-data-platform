//go:build integration

package startable

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const region = `[{"name":"region","label":"Region","type":"string","required":true}]`

// add saves an automation of one version that takes params.
func add(t *testing.T, db *sql.DB, name, params string) string {
	t.Helper()
	var id string
	require.NoError(t, db.QueryRow(`INSERT INTO scripts (name, owner_email, params) VALUES ($1, 'jane@example.com', $2) RETURNING id::text`, name, params).Scan(&id))
	exec(t, db, `INSERT INTO script_versions (script_id, version, params) VALUES ($1, 1, $2)`, id, params)
	return id
}

func exec(t *testing.T, db *sql.DB, stmt string, args ...any) {
	t.Helper()
	_, err := db.Exec(stmt, args...)
	require.NoError(t, err)
}

func TestRead_RealDB(t *testing.T) {
	db := testdb.New(t)
	fine, needs, off, old := add(t, db, "fine", `[]`), add(t, db, "needs", region), add(t, db, "off", `[]`), add(t, db, "old", `[]`)
	exec(t, db, `UPDATE scripts SET enabled = FALSE WHERE id = $1`, off)
	exec(t, db, `UPDATE scripts SET status = 'superseded', superseded_by = 'fine' WHERE id = $1`, old)
	for _, id := range []string{fine, needs, off, old} {
		exec(t, db, `INSERT INTO script_schedules (script_id, cron_spec) VALUES ($1, '@daily')`, id)
	}
	exec(t, db, `INSERT INTO script_schedules (script_id, cron_spec, params) VALUES ($1, '@hourly', '{"region":"north"}')`, needs)
	exec(t, db, `INSERT INTO script_schedules (script_id, cron_spec, enabled) VALUES ($1, '@hourly', FALSE)`, needs)
	exec(t, db, `INSERT INTO webhook_sources (name, connection_name, enabled) VALUES ('orders', 'pg', TRUE), ('paused', 'pg', FALSE)`)
	exec(t, db, `INSERT INTO script_webhook_handlers (script_id, source) VALUES ($1, 'orders'), ($1, 'paused'), ($1, 'gone'), ($2, 'orders')`, fine, needs)
	exec(t, db, `INSERT INTO script_data_handlers (script_id, file_kind, file_id) VALUES ($1, 'resource', 'gone')`, fine)
	exec(t, db, `INSERT INTO call_handlers (script_id, kind, connection) VALUES ($1, 'policy', 'crm'), ($1, 'watch', 'crm'), ($2, 'watch', 'old-crm')`, off, fine)
	exec(t, db, `INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app', 'shop', 'jane@example.com', 'jane@example.com')`)
	exec(t, db, `INSERT INTO application_environments (application_id, name, position) VALUES ('app', 'dev', 1), ('app', 'prod', 2)`)
	pinned := add(t, db, "pinned", `[]`)
	exec(t, db, `INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES ('app', 'script', $1, 'jane@example.com')`, pinned)
	exec(t, db, `INSERT INTO script_schedules (script_id, cron_spec, environment) VALUES ($1, '@daily', 'staging')`, pinned)

	odd := add(t, db, "odd", `[]`)
	exec(t, db, `INSERT INTO script_schedules (script_id, cron_spec, timezone) VALUES ($1, '@daily', 'Europe/Atlantis')`, odd)

	r := Reader{DB: db, Now: time.Now, Connection: func(name string) bool { return name == "crm" }}
	got, err := r.Read(context.Background(), nil)
	require.NoError(t, err)
	by := map[string][]string{}
	for _, p := range got {
		assert.NotEmpty(t, p.Handler)
		by[p.Script+" "+p.Kind] = append(by[p.Script+" "+p.Kind], p.Reason)
	}
	assert.NotContains(t, by, fine+" schedule")
	assert.ElementsMatch(t, []string{"The source is turned off.", "The source was deleted. It starts again if a source with the same name is created."}, by[fine+" webhook"])
	assert.Equal(t, []string{"The file was deleted."}, by[fine+" data"])
	assert.Equal(t, []string{"The connection “old-crm” does not exist any more."}, by[fine+" watch"])
	assert.Equal(t, []string{"The schedule has no value for “Region”, which the automation needs now."}, by[needs+" schedule"], "not the one with a value, nor the one that is off")
	assert.Equal(t, []string{"The automation needs a value for “Region”, and the event does not give one."}, by[needs+" webhook"])
	assert.Equal(t, []string{"The automation is turned off."}, by[off+" schedule"])
	assert.Equal(t, []string{"The automation is turned off."}, by[off+" watch"])
	assert.NotContains(t, by, off+" policy", "a policy goes on working")
	assert.Equal(t, []string{"The automation is outdated. Use “fine” instead."}, by[old+" schedule"])
	require.Len(t, by[pinned+" schedule"], 1)
	assert.Contains(t, by[pinned+" schedule"][0], `no environment "staging"`)

	require.Len(t, by[odd+" schedule"], 1)
	assert.Contains(t, by[odd+" schedule"][0], "The schedule cannot be read:")

	one, err := r.Read(context.Background(), []string{old})
	require.NoError(t, err)
	require.Len(t, one, 1)
	none, err := r.Read(context.Background(), []string{})
	require.NoError(t, err)
	assert.Empty(t, none)
}
