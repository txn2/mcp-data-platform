package portalstore

import (
	"context"
	"database/sql/driver"
	"slices"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// headRow is an asset row at version 7, as every read of one scans it, with the
// columns only that read has after it.
func headRow(id string, columns []string, values ...driver.Value) *sqlmock.Rows {
	names := []string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer",
		"thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version",
		"created_at", "updated_at", "deleted_at", "idempotency_key",
	}
	now := time.Now()
	row := []driver.Value{
		id, "u1", "", "Rates", "", "text/plain", "b", "seven", "", "", 0, 0, 0, "", 0, int64(70),
		[]byte(`[]`), []byte(`{}`), "", 7, now, now, nil, "",
	}
	return sqlmock.NewRows(slices.Concat(names, columns)).AddRow(slices.Concat(row, values)...)
}

// TestARunIsShownAnAssetAtTheVersionItIsHeldTo covers every read that answers
// with an asset's row: a listing says no more of a newer version than a read of
// the asset does.
func TestARunIsShownAnAssetAtTheVersionItIsHeldTo(t *testing.T) {
	run := &producedby.Run{ID: "sr_1"}
	run.Hold(producedby.TargetAsset, "a1", producedby.HeldVersion{Version: 6, SizeBytes: 60, ContentType: "text/csv", Bucket: "b", Key: "six"})
	ctx := producedby.InRun(context.Background(), run)
	assetColumns := []string{"max_versions", "released_version", "published_version", "status", "verification"}
	point := func(id string) *sqlmock.Rows { return headRow(id, assetColumns, nil, 0, 0, nil, nil) }

	reads := map[string]func(t *testing.T, mock sqlmock.Sqlmock, s portaldomain.AssetStore, shares portaldomain.ShareStore, id string) portaldomain.Asset{
		"one": func(t *testing.T, mock sqlmock.Sqlmock, s portaldomain.AssetStore, _ portaldomain.ShareStore, id string) portaldomain.Asset {
			t.Helper()
			mock.ExpectQuery("FROM portal_assets").WillReturnRows(point(id))
			got, err := s.Get(ctx, id)
			require.NoError(t, err)
			return *got
		},
		"several": func(t *testing.T, mock sqlmock.Sqlmock, s portaldomain.AssetStore, _ portaldomain.ShareStore, id string) portaldomain.Asset {
			t.Helper()
			mock.ExpectQuery("FROM portal_assets").WillReturnRows(point(id))
			got, err := s.GetByIDs(ctx, []string{id})
			require.NoError(t, err)
			return *got[id]
		},
		"a listing": func(t *testing.T, mock sqlmock.Sqlmock, s portaldomain.AssetStore, _ portaldomain.ShareStore, id string) portaldomain.Asset {
			t.Helper()
			mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			mock.ExpectQuery("FROM portal_assets").WillReturnRows(point(id))
			mock.ExpectQuery("SELECT ci.asset_id").WillReturnRows(sqlmock.NewRows([]string{"asset_id", "id", "name"}))
			got, _, err := s.List(ctx, portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner("u1", "")})
			require.NoError(t, err)
			require.Len(t, got, 1)
			return got[0]
		},
		"those shared": func(t *testing.T, mock sqlmock.Sqlmock, _ portaldomain.AssetStore, shares portaldomain.ShareStore, id string) portaldomain.Asset {
			t.Helper()
			mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			mock.ExpectQuery("FROM portal_shares").WillReturnRows(headRow(id,
				[]string{"share_id", "created_by", "share_created_at", "permission", "shared_with_persona"}, "s1", "u1", time.Now(), "viewer", ""))
			got, _, err := shares.ListSharedWithUser(ctx, "u2", "", 10, 0)
			require.NoError(t, err)
			require.Len(t, got, 1)
			return got[0].Asset
		},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			store, shares := NewPostgresAssetStore(db, nil), NewPostgresShareStore(db)

			held := read(t, mock, store, shares, "a1")
			assert.Equal(t, []any{6, int64(60), "text/csv", "six"}, []any{held.CurrentVersion, held.SizeBytes, held.ContentType, held.S3Key})
			other := read(t, mock, store, shares, "a2")
			assert.Equal(t, []any{7, "seven"}, []any{other.CurrentVersion, other.S3Key}, "a file the run is not held on is served as it is")
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
