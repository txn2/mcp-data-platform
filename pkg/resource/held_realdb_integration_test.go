//go:build integration

package resource

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestResourceVersions_RealDB_AVersionARunNeedsIsKept prunes past a version a
// run waits on: it stays until the run ends, and then goes like any other. Who
// wrote each version is on its row.
func TestResourceVersions_RealDB_AVersionARunNeedsIsKept(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	store := NewPostgresStore(db)
	versions := store.(VersionStore)
	require.NoError(t, store.Insert(ctx, Resource{
		ID: "res_held", Scope: ScopeGlobal, Path: "data", Filename: "a.csv", DisplayName: "a.csv",
		MIMEType: "text/csv", S3Key: "k0", URI: "mcp://global/data/a.csv", UploaderSub: "sub-1",
	}))
	written := producedby.InRun(ctx, &producedby.Run{ID: "sr_writer"})
	for i, key := range []string{"k1", "k2", "k3", "k4"} {
		in := ctx
		if i == 1 {
			in = written
		}
		_, err := versions.AddRevision(in, Revision{ResourceID: "res_held", MIMEType: "text/csv", S3Key: key})
		require.NoError(t, err)
	}
	var by string
	require.NoError(t, db.QueryRow(`SELECT written_by_run FROM file_versions WHERE kind = 'resource' AND file_id = 'res_held' AND version = 2`).Scan(&by))
	assert.Equal(t, "sr_writer", by)

	for _, q := range []string{
		`INSERT INTO scripts (id, name, owner_email) VALUES ('0b7c9d1e-0000-4000-8000-000000000001', 'sync', 'sam@example.com')`,
		`INSERT INTO script_versions (id, script_id, version, author) VALUES ('0b7c9d1e-0000-4000-8000-000000000002', '0b7c9d1e-0000-4000-8000-000000000001', 1, 'sam@example.com')`,
		`INSERT INTO script_runs (id, script_id, script_version_id, version, status) VALUES ('sr_1', '0b7c9d1e-0000-4000-8000-000000000001', '0b7c9d1e-0000-4000-8000-000000000002', 1, 'waiting')`,
		`INSERT INTO script_run_files (run_id, file_kind, file_id, version, gated) VALUES ('sr_1', 'resource', 'res_held', 1, TRUE)`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	pruned, err := versions.PruneVersions(ctx, "res_held", MinMaxVersions)
	require.NoError(t, err)
	for _, v := range pruned {
		assert.NotEqual(t, 1, v.Version, "the version the run waits on is kept")
	}
	_, err = versions.GetVersion(ctx, "res_held", 1)
	require.NoError(t, err)

	_, err = db.Exec(`UPDATE script_runs SET status = 'succeeded' WHERE id = 'sr_1'`)
	require.NoError(t, err)
	pruned, err = versions.PruneVersions(ctx, "res_held", MinMaxVersions)
	require.NoError(t, err)
	require.Len(t, pruned, 1, "and goes once the run has ended")
	assert.Equal(t, 1, pruned[0].Version)
}
