//go:build integration

package storagecap

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestHolds_RealDB: every table and index there is has a word for what it holds, and the
// record of events, which is kept in parts, is as large as its parts.
func TestHolds_RealDB(t *testing.T) {
	db := testdb.New(t)
	v, err := readDatabase(t.Context(), db, 0)
	require.NoError(t, err)
	assert.Greater(t, len(v.Tables), 200, "all of them, not the largest")
	for _, table := range v.Tables {
		assert.NotEmpty(t, table.Holds, "%s: add what it holds to holds.go", table.Name)
		if table.Name == "audit_logs" {
			assert.Positive(t, table.Bytes)
		}
	}
}

func TestFiles_RealDB(t *testing.T) {
	db := testdb.New(t)
	svc := New(Deps{DB: db, Settings: NewSettingsStore(db)})
	for _, q := range []string{
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, size_bytes, thumbnail_s3_key)
		 VALUES ('a1','u','ann@example.com','Returns by region','text/html','portal','k/a1/2',1,'k/a1/pic'), ('a2','u','ann@example.com','Holiday staffing','text/html','','k/a2/1',1,'')`,
		`UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'a2'`,
		`INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes, created_by) VALUES
		 ('v1','a1',1,'k/a1/1','portal','text/html',1,'u'), ('v2','a1',2,'k/a1/2','portal','text/html',1,'u')`,
		`INSERT INTO resources (id, scope, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		 VALUES ('r1','global','p','f.csv','Store list','','text/csv',4,'k/r1','mcp://global/p/f.csv','u','u@example.com')`,
		`INSERT INTO storage_scans (id, duration_seconds, objects, finished_at) VALUES (1, 2, 3, '2026-12-24T02:00:00Z')`,
		`INSERT INTO storage_findings (bucket, purpose, unused, missing, unused_files, missing_files) VALUES ('portal','portal_assets', 1204, 5,
		 '[{"key":"x/small.png","bytes":5,"saved_at":"2026-12-23T09:20:00Z"},{"key":"x/large.html","bytes":500,"saved_at":"2026-12-22T09:20:00Z"}]',
		 '[{"key":"k/a1/2"},{"key":"k/a1/1"},{"key":"k/a1/pic"},{"key":"k/a2/1"},{"key":"k/r1"},{"key":"gone/since"}]')`,
	} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	req := listquery.Request{Page: 1, PerPage: 50}
	got, err := svc.Files(t.Context(), Unused, "portal", "portal_assets", req)
	require.NoError(t, err)
	assert.Equal(t, int64(1204), got.Counted)
	assert.Equal(t, "2026-12-24T02:00:00Z", got.CountedAt.Format(time.RFC3339))
	require.Len(t, got.Items, 2)
	assert.Equal(t, "x/large.html", got.Items[0].Key, "the largest first")

	got, err = svc.Files(t.Context(), Missing, "portal", "portal_assets", req)
	require.NoError(t, err)
	require.Len(t, got.Items, 5, "an entry deleted since is left out")
	by := map[string]Entry{}
	for _, f := range got.Items {
		by[f.Key] = *f.Entry
	}
	assert.Equal(t, "content", by["k/a1/2"].Part, "the asset itself, not its version")
	assert.Equal(t, "version", by["k/a1/1"].Part)
	assert.Equal(t, 1, by["k/a1/1"].Version)
	assert.Equal(t, "picture", by["k/a1/pic"].Part)
	assert.True(t, by["k/a2/1"].InTrash)
	assert.Equal(t, "resource", by["k/r1"].Kind)
	assert.Equal(t, "Holiday staffing", got.Items[0].Entry.Name, "by name")

	got, err = svc.Files(t.Context(), Missing, "other", "portal_assets", req)
	require.NoError(t, err)
	assert.Empty(t, got.Items)
	assert.Nil(t, got.CountedAt, "never counted")

	require.NoError(t, db.Close())
	_, err = svc.Files(t.Context(), Unused, "portal", "portal_assets", req)
	require.Error(t, err)
}

func TestHistoryByDay_RealDB(t *testing.T) {
	db := testdb.New(t)
	at := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	svc := New(Deps{DB: db, Settings: NewSettingsStore(db), Now: func() time.Time { return at }})
	for hours := range 72 {
		_, err := db.ExecContext(t.Context(), `INSERT INTO storage_samples (store, sampled_at, used_bytes) VALUES ('database', $1, $2)`,
			at.Add(-time.Duration(hours)*time.Hour), 1000-hours)
		require.NoError(t, err)
	}
	zone, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	points, err := svc.HistoryByDay(t.Context(), "database", 7, zone)
	require.NoError(t, err)
	require.Len(t, points, 4)
	assert.Equal(t, int64(1000), points[3].Used, "the last day so far")
	assert.Equal(t, "2026-12-23T22:00:00Z", points[2].At.Format(time.RFC3339), "the last sample before midnight in Berlin")
}
