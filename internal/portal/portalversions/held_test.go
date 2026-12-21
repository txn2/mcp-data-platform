package portalversions

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// TestARunReadsTheVersionItIsHeldTo covers every way a run reaches an asset's
// versions: none answers one newer than the version approved.
func TestARunReadsTheVersionItIsHeldTo(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := NewPostgres(db, nil, nil, nil)
	run := &producedby.Run{ID: "sr_1"}
	run.Hold(producedby.TargetAsset, "a1", producedby.HeldVersion{Version: 6})
	ctx := producedby.InRun(context.Background(), run)
	rows := func(versions ...int) *sqlmock.Rows {
		out := sqlmock.NewRows([]string{
			"id", "asset_id", "version", "s3_key", "s3_bucket", "content_type", "size_bytes", "created_by", "change_summary", "created_at", "metadata",
		})
		for _, v := range versions {
			out.AddRow("v", "a1", v, "k", "b", "text/csv", 1, "sam", "", time.Now(), []byte(`{}`))
		}
		return out
	}

	_, err = store.GetByVersion(ctx, "a1", 7)
	require.ErrorIs(t, err, sql.ErrNoRows, "a newer version reads as one that is not kept")
	mock.ExpectQuery("AND version = ").WithArgs("a1", 6).WillReturnRows(rows(6))
	latest, err := store.GetLatest(ctx, "a1")
	require.NoError(t, err)
	assert.Equal(t, 6, latest.Version)
	mock.ExpectQuery("COUNT").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(2))
	mock.ExpectQuery("ORDER BY version DESC").WillReturnRows(rows(7, 6))
	kept, _, err := store.ListByAsset(ctx, "a1", 10, 0)
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Equal(t, 6, kept[0].Version)

	mock.ExpectBegin()
	mock.ExpectQuery("FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"current_version", "max_versions"}).AddRow(7, 0))
	mock.ExpectExec("INSERT INTO portal_asset_versions").
		WithArgs("v8", "a1", 8, "eight", "b", "text/csv", int64(1), "sam", "", []byte(`{}`), false, "sr_1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE portal_assets").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	_, err = store.CreateVersion(ctx, portaldomain.AssetVersion{ID: "v8", AssetID: "a1", S3Key: "eight", S3Bucket: "b", ContentType: "text/csv", SizeBytes: 1, CreatedBy: "sam"})
	require.NoError(t, err)
	at, _ := run.Held(producedby.TargetAsset, "a1")
	assert.Equal(t, producedby.HeldVersion{Version: 8, SizeBytes: 1, ContentType: "text/csv", Bucket: "b", Key: "eight"}, at, "the run reads back what it wrote")
	require.NoError(t, mock.ExpectationsWereMet())
}
