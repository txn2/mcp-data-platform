package resource

import (
	"context"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// TestARunReadsTheVersionItIsHeldTo covers every way a run reaches a
// resource's versions: none answers one newer than the version approved, and
// one the run wrote itself is read back.
func TestARunReadsTheVersionItIsHeldTo(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := NewPostgresStore(db)
	versions, ok := store.(VersionStore)
	require.True(t, ok)
	run := &producedby.Run{ID: "sr_1"}
	run.Hold(producedby.TargetResource, "r1", producedby.HeldVersion{Version: 6, SizeBytes: 60, ContentType: "text/csv", Key: "six"})
	ctx := producedby.InRun(context.Background(), run)

	head := Resource{ID: "r1", S3Key: "seven", SizeBytes: 70, MIMEType: "text/plain"}
	servedAt(ctx, &head)
	assert.Equal(t, Resource{ID: "r1", S3Key: "six", SizeBytes: 60, MIMEType: "text/csv"}, head)
	other := Resource{ID: "r2", S3Key: "seven"}
	servedAt(ctx, &other)
	assert.Equal(t, "seven", other.S3Key, "a file the run is not held on is served as it is")

	_, err = versions.GetVersion(ctx, "r1", 7)
	require.True(t, IsNotFound(err), "a newer version reads as one that is not kept: %v", err)
	row := func(rows *sqlmock.Rows, n int, key string) *sqlmock.Rows {
		return rows.AddRow("r1", n, "text/csv", int64(1), key, "", "", nil, "", nil, []byte(`{}`), time.Now())
	}
	mock.ExpectQuery("FROM resource_versions").WillReturnRows(row(row(versionRows(), 7, "seven"), 6, "six"))
	kept, err := versions.ListVersions(ctx, "r1")
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Equal(t, 6, kept[0].Version)

	mock.ExpectBegin()
	mock.ExpectQuery("FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("r1"))
	mock.ExpectQuery("INSERT INTO resource_versions").
		WithArgs("r1", "text/csv", int64(1), "eight", "", "", nil, "", "", []byte(`{}`), false, "sr_1").
		WillReturnRows(row(versionRows(), 8, "eight"))
	mock.ExpectQuery("UPDATE resources").WillReturnRows(sqlmock.NewRows([]string{"index_policy", "scope", "scope_id", "path"}).AddRow("full", "global", "", "samples"))
	mock.ExpectCommit()
	_, err = versions.AddRevision(ctx, Revision{ResourceID: "r1", MIMEType: "text/csv", SizeBytes: 1, S3Key: "eight"})
	require.NoError(t, err)
	servedAt(ctx, &head)
	assert.Equal(t, "eight", head.S3Key, "the run reads back what it wrote")
	require.NoError(t, mock.ExpectationsWereMet())
}
