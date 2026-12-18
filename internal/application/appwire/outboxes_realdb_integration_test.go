//go:build integration

package appwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// A move off a shared schema reads the running runs of the application's
// scripts in that environment; a run of the last, "", holds no other (#3151).
func TestRealDB_RunningJobNamesTheEnvironmentsRun(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	apps := appstore.New(db)
	scripts := scriptstore.New(db)
	const owner = "jane@example.com"
	app := &application.Application{Name: "shop", OwnerEmail: owner, CreatedBy: owner}
	require.NoError(t, apps.Create(ctx, app))
	sc := &script.Script{Name: "nightly-sync", Source: "def main():\n    return 1\n", OwnerEmail: owner, Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: owner}))
	other := &script.Script{Name: "elsewhere", Source: "def main():\n    return 1\n", OwnerEmail: owner, Enabled: true}
	require.NoError(t, scripts.Create(ctx, other, script.Author{Email: owner}))
	require.NoError(t, apps.AddPart(ctx, app.ID, application.Part{Kind: application.KindScript, ID: sc.ID, AddedBy: owner}))

	run := func(id, scriptID, status, env string) {
		_, err := db.ExecContext(ctx, `INSERT INTO script_runs (id, script_id, script_version_id, status, started_at, environment)
			SELECT $1, $2, v.id, $3, '2026-12-17 02:00:00+00', $4 FROM script_versions v WHERE v.script_id = $2 LIMIT 1`,
			id, scriptID, status, env)
		require.NoError(t, err)
	}
	run("dpx_done", sc.ID, "succeeded", "staging")
	run("dpx_other", other.ID, "running", "staging")
	find := runningJob(db)
	got, err := find(ctx, app.ID, "staging")
	require.NoError(t, err)
	assert.Empty(t, got, "a finished run and another application's script do not hold a move")

	run("dpx_prod", sc.ID, "running", "")
	got, err = find(ctx, app.ID, "staging")
	require.NoError(t, err)
	assert.Empty(t, got, "a run of the last environment does not hold staging")
	run("dpx_staging", sc.ID, "running", "staging")
	got, err = find(ctx, app.ID, "staging")
	require.NoError(t, err)
	assert.Equal(t, "nightly-sync, started 2026-12-17 02:00 UTC", got)
}
