package portalstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/savedat"
	"github.com/txn2/mcp-data-platform/internal/thumbtypes"
)

// --- AssetStore tests ---

func TestPostgresAssetStoreInsert(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	asset := portaldomain.Asset{
		ID:          "abc123",
		OwnerID:     "user1",
		Name:        "Test Dashboard",
		Description: "A test",
		ContentType: "text/html",
		S3Bucket:    "portal",
		S3Key:       "user1/abc123/content.html",
		SizeBytes:   1024,
		Tags:        []string{"dashboard"},
		Provenance:  portaldomain.Provenance{SessionID: "sess1"},
		SessionID:   "sess1",
	}

	mock.ExpectExec("INSERT INTO portal_assets").
		WithArgs(
			asset.ID, asset.OwnerID, asset.OwnerEmail, asset.Name, asset.Description,
			asset.ContentType, asset.S3Bucket, asset.S3Key, asset.SizeBytes,
			sqlmock.AnyArg(), sqlmock.AnyArg(), asset.SessionID, 0, nil,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	err = store.Insert(context.Background(), asset)
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresAssetStoreInsertNilTags pins the normalization that a nil
// Tags slice is persisted as JSON `[]` rather than `null`. Persisting
// `null` is what blanked the portal: the React asset list calls
// `asset.tags.slice(0, 3)` and one null tags row brings down the entire
// React tree with no error boundary.
// TestPostgresAssetStoreInsertNilTags pins the normalization that a nil
// Tags slice is persisted as JSON `[]` rather than `null`. Persisting
// `null` is what blanked the portal: the React asset list calls
// `asset.tags.slice(0, 3)` and one null tags row brings down the entire
// React tree with no error boundary.
func TestPostgresAssetStoreInsertNilTags(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	asset := portaldomain.Asset{
		ID:          "abc123",
		OwnerID:     "user1",
		Name:        "Untagged Export",
		ContentType: "application/json",
		S3Bucket:    "portal",
		S3Key:       "user1/abc123/content.json",
		SizeBytes:   42,
		Tags:        nil, // simulate api_export with no tags supplied
	}

	mock.ExpectExec("INSERT INTO portal_assets").
		WithArgs(
			asset.ID, asset.OwnerID, asset.OwnerEmail, asset.Name, asset.Description,
			asset.ContentType, asset.S3Bucket, asset.S3Key, asset.SizeBytes,
			[]byte("[]"), sqlmock.AnyArg(), asset.SessionID, 0, nil,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, store.Insert(context.Background(), asset))
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresAssetStoreGetNullTags pins the read-side normalization:
// rows that were persisted before the Insert fix may still hold the
// literal JSON `null` for tags. The Get path must surface an empty
// slice so the portal API response is always `"tags": []`.
// TestPostgresAssetStoreGetNullTags pins the read-side normalization:
// rows that were persisted before the Insert fix may still hold the
// literal JSON `null` for tags. The Get path must surface an empty
// slice so the portal API response is always `"tags": []`.
func TestPostgresAssetStoreGetNullTags(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	now := time.Now()
	prov, _ := json.Marshal(portaldomain.Provenance{})

	rows := sqlmock.NewRows([]string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
	}).AddRow(
		"abc123", "user1", "user1@example.com", "Untagged", "", "application/json", "portal", "key1",
		"", "", 0, 0, 0, "", 0, int64(42), []byte("null"), prov, "", 1, now, now, nil, "", nil, 0, 0, nil, nil,
	)

	mock.ExpectQuery("SELECT .+ FROM portal_assets WHERE id").
		WithArgs("abc123").
		WillReturnRows(rows)

	asset, err := store.Get(context.Background(), "abc123")
	require.NoError(t, err)
	assert.NotNil(t, asset.Tags, "stored JSON null must surface as a non-nil slice")
	assert.Equal(t, []string{}, asset.Tags)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreGet(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	now := time.Now()

	tags, _ := json.Marshal([]string{"report"})
	prov, _ := json.Marshal(portaldomain.Provenance{SessionID: "sess1"})

	rows := sqlmock.NewRows([]string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
	}).AddRow(
		"abc123", "user1", "user1@example.com", "Test", "desc", "text/html", "portal", "key1",
		"", "", 0, 0, 0, "", 0, int64(512), tags, prov, "sess1", 1, now, now, nil, "", nil, 0, 0, nil, nil,
	)

	mock.ExpectQuery("SELECT .+ FROM portal_assets WHERE id").
		WithArgs("abc123").
		WillReturnRows(rows)

	asset, err := store.Get(context.Background(), "abc123")
	require.NoError(t, err)
	assert.Equal(t, "abc123", asset.ID)
	assert.Equal(t, "user1", asset.OwnerID)
	assert.Equal(t, "user1@example.com", asset.OwnerEmail)
	assert.Equal(t, []string{"report"}, asset.Tags)
	assert.Nil(t, asset.DeletedAt)
	assert.Empty(t, asset.ThumbnailSkipped, "a page within the bound is not skipped")
	assert.Zero(t, asset.ThumbnailSourceLimit)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresAssetStoreGetReportsASkippedTile pins #2072: an HTML page past
// the source bound is never claimed, and the read says so, with the bound,
// rather than reading like a tile not drawn yet.
func TestPostgresAssetStoreGetReportsASkippedTile(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	now := time.Now()
	prov, _ := json.Marshal(portaldomain.Provenance{})

	rows := sqlmock.NewRows([]string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
	}).AddRow(
		"dash1", "user1", "user1@example.com", "Dashboard", "", "text/html", "portal", "key1",
		"", "", 0, 0, 0, "", 0, int64(1_290_000), []byte("[]"), prov, "", 3, now, now, nil, "", nil, 0, 0, nil, nil,
	)
	mock.ExpectQuery("SELECT .+ FROM portal_assets WHERE id").
		WithArgs("dash1").
		WillReturnRows(rows)

	asset, err := store.Get(context.Background(), "dash1")
	require.NoError(t, err)
	assert.Equal(t, thumbtypes.SkippedOverSourceLimit, asset.ThumbnailSkipped)
	assert.Equal(t, int64(thumbtypes.DefaultSourceLimit), asset.ThumbnailSourceLimit)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreGetNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectQuery("SELECT .+ FROM portal_assets WHERE id").
		WithArgs("missing").
		WillReturnError(fmt.Errorf("sql: no rows in result set"))

	_, err = store.Get(context.Background(), "missing")
	assert.Error(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreGetByIdempotencyKey(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	now := time.Now()
	tags, _ := json.Marshal([]string{"export"})
	prov, _ := json.Marshal(portaldomain.Provenance{SessionID: "sess1"})

	rows := sqlmock.NewRows([]string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
	}).AddRow(
		"abc123", "user1", "user1@example.com", "Export", "desc", "text/csv", "portal", "key1",
		"", "", 0, 0, 0, "", 0, int64(1024), tags, prov, "sess1", 1, now, now, nil, "dedup-key-1", nil, 0, 0, nil, nil,
	)

	mock.ExpectQuery("SELECT .+ FROM portal_assets WHERE owner_id").
		WithArgs("user1", "dedup-key-1").
		WillReturnRows(rows)

	asset, err := store.GetByIdempotencyKey(context.Background(), "user1", "dedup-key-1")
	require.NoError(t, err)
	assert.Equal(t, "abc123", asset.ID)
	assert.Equal(t, "dedup-key-1", asset.IdempotencyKey)
	assert.Equal(t, []string{"export"}, asset.Tags)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreGetByIdempotencyKeyNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectQuery("SELECT .+ FROM portal_assets WHERE owner_id").
		WithArgs("user1", "missing-key").
		WillReturnError(fmt.Errorf("sql: no rows in result set"))

	_, err = store.GetByIdempotencyKey(context.Background(), "user1", "missing-key")
	assert.Error(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreInsertWithIdempotencyKey(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	asset := portaldomain.Asset{
		ID:             "abc123",
		OwnerID:        "user1",
		Name:           "Export",
		ContentType:    "text/csv",
		S3Bucket:       "portal",
		S3Key:          "key1",
		Tags:           []string{},
		Provenance:     portaldomain.Provenance{},
		IdempotencyKey: "dedup-key-1",
	}

	mock.ExpectExec("INSERT INTO portal_assets").
		WithArgs(
			asset.ID, asset.OwnerID, asset.OwnerEmail, asset.Name, asset.Description,
			asset.ContentType, asset.S3Bucket, asset.S3Key, asset.SizeBytes,
			sqlmock.AnyArg(), sqlmock.AnyArg(), asset.SessionID, 0,
			sqlmock.AnyArg(), // idempotency_key (pointer)
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	err = store.Insert(context.Background(), asset)
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreList(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	now := time.Now()

	tags, _ := json.Marshal([]string{})
	prov, _ := json.Marshal(portaldomain.Provenance{})

	// Count query
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	// Select query
	dataRows := sqlmock.NewRows([]string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
	}).AddRow(
		"abc123", "user1", "", "Test", "", "text/html", "portal", "key1",
		"", "", 0, 0, 0, "", 0, int64(100), tags, prov, "", 1, now, now, nil, "", nil, 0, 0, nil, nil,
	)
	mock.ExpectQuery("SELECT .+ FROM portal_assets").WillReturnRows(dataRows)

	// populateCollections query
	mock.ExpectQuery("SELECT ci.asset_id").WillReturnRows(
		sqlmock.NewRows([]string{"asset_id", "id", "name"}),
	)

	assets, total, err := store.List(context.Background(), portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner("user1", "")})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Len(t, assets, 1)
	assert.Equal(t, "abc123", assets[0].ID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreUpdate(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets").
		WillReturnResult(sqlmock.NewResult(0, 1))

	name := "New Name"
	err = store.Update(context.Background(), "abc123", portaldomain.AssetUpdate{Name: &name})
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresAssetStoreUpdate_ThumbnailAttempts holds #1868: a recorded
// result ends the lease and clears the attempts; a request to draw the tile
// again clears the attempts and leaves the lease a worker may hold.
func TestPostgresAssetStoreUpdate_ThumbnailAttempts(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec(`UPDATE portal_assets SET thumbnail_claimed_until = \$1, thumbnail_attempts = \$2 WHERE`).
		WithArgs(nil, 0, "a1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, store.Update(context.Background(), "a1", portaldomain.AssetUpdate{ReleaseThumbnailClaim: true}))

	mock.ExpectExec(`UPDATE portal_assets SET thumbnail_attempts = \$1 WHERE`).
		WithArgs(0, "a2").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, store.Update(context.Background(), "a2", portaldomain.AssetUpdate{ResetThumbnailAttempts: true}))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreUpdateAllFields(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets").
		WillReturnResult(sqlmock.NewResult(0, 1))

	name := "New"
	desc := "Desc"
	err = store.Update(context.Background(), "abc123", portaldomain.AssetUpdate{
		Name:        &name,
		Description: &desc,
		Tags:        []string{"tag1"},
		ContentType: "text/csv",
		S3Key:       "new/key",
		SizeBytes:   2048,
		HasContent:  true,
	})
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreUpdateNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets").
		WillReturnResult(sqlmock.NewResult(0, 0))

	name := "x"
	err = store.Update(context.Background(), "missing", portaldomain.AssetUpdate{Name: &name})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found or deleted")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreUpdateClearDescription(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets").
		WillReturnResult(sqlmock.NewResult(0, 1))

	empty := ""
	err = store.Update(context.Background(), "abc123", portaldomain.AssetUpdate{Description: &empty})
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreUpdateThumbnailKey(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets").
		WillReturnResult(sqlmock.NewResult(0, 1))

	thumbKey := "portal/u1/a1/thumbnail.png"
	err = store.Update(context.Background(), "abc123", portaldomain.AssetUpdate{ThumbnailS3Key: &thumbKey})
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreUpdateThumbnailDarkKey(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	// The query must set the dark column specifically.
	mock.ExpectExec("UPDATE portal_assets SET thumbnail_dark_s3_key").
		WillReturnResult(sqlmock.NewResult(0, 1))

	darkKey := "portal/u1/a1/thumbnail_dark.png"
	err = store.Update(context.Background(), "abc123", portaldomain.AssetUpdate{ThumbnailDarkS3Key: &darkKey})
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreUpdateClearThumbnail(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets").
		WillReturnResult(sqlmock.NewResult(0, 1))

	empty := ""
	err = store.Update(context.Background(), "abc123", portaldomain.AssetUpdate{ThumbnailS3Key: &empty})
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// The column the portal's Updated sort orders by and every asset card shows.
// A capture must not touch it, and everything else must (#1466).
func TestPostgresAssetStoreUpdateStampsOnlyAuthoredChanges(t *testing.T) {
	thumbKey := "portal/u1/a1/.thumbnail.png"
	version := 3
	name := "New Name"

	tests := []struct {
		name      string
		update    portaldomain.AssetUpdate
		wantStamp bool
	}{
		{
			name:      "a light capture leaves updated_at alone",
			update:    portaldomain.AssetUpdate{ThumbnailS3Key: &thumbKey, ThumbnailVersion: &version},
			wantStamp: false,
		},
		{
			name:      "a dark capture leaves updated_at alone",
			update:    portaldomain.AssetUpdate{ThumbnailDarkS3Key: &thumbKey, ThumbnailDarkVersion: &version},
			wantStamp: false,
		},
		{
			name:      "a rename stamps it",
			update:    portaldomain.AssetUpdate{Name: &name},
			wantStamp: true,
		},
		{
			name:      "a tag change stamps it",
			update:    portaldomain.AssetUpdate{Tags: []string{"q4"}},
			wantStamp: true,
		},
		{
			name: "replaced content stamps it",
			update: portaldomain.AssetUpdate{
				ContentType: "text/csv", S3Key: "portal/u1/a1/v2/content.csv",
				SizeBytes: 90, HasContent: true,
			},
			wantStamp: true,
		},
		{
			name: "a content write that blanks the pointers stamps it",
			update: portaldomain.AssetUpdate{
				HasContent: true, ThumbnailS3Key: &thumbKey, ThumbnailVersion: &version,
			},
			wantStamp: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var executed string
			db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(
				sqlmock.QueryMatcherFunc(func(_, actualSQL string) error {
					executed = actualSQL
					return nil
				})))
			require.NoError(t, err)
			defer db.Close() //nolint:errcheck // test cleanup

			store := NewPostgresAssetStore(db, nil)
			mock.ExpectExec("UPDATE portal_assets").WillReturnResult(sqlmock.NewResult(0, 1))

			require.NoError(t, store.Update(context.Background(), "abc123", tt.update))
			assert.Equal(t, tt.wantStamp, strings.Contains(executed, "updated_at"),
				"statement executed: %s", executed)
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestPostgresAssetStoreUpdateNoFields(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	err = store.Update(context.Background(), "abc123", portaldomain.AssetUpdate{})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no fields to update")
}

func TestPostgresAssetStoreSoftDelete(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets SET deleted_at").
		WillReturnResult(sqlmock.NewResult(0, 1))

	err = store.SoftDelete(context.Background(), "abc123")
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreSoftDeleteNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets SET deleted_at").
		WillReturnResult(sqlmock.NewResult(0, 0))

	err = store.SoftDelete(context.Background(), "missing")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found or already deleted")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// --- ShareStore tests ---

func TestPostgresShareStoreInsert(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	expires := time.Now().Add(24 * time.Hour)

	share := portaldomain.Share{
		ID:        "share1",
		AssetID:   "abc123",
		Token:     "tok123",
		CreatedBy: "user1",
		ExpiresAt: &expires,
	}

	stored := time.Date(2026, 8, 27, 8, 17, 40, 0, time.UTC)
	mock.ExpectQuery("INSERT INTO portal_shares").
		WithArgs(share.ID, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), share.Token, share.CreatedBy, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), share.HideExpiration, share.NoticeText, "viewer", "explicit", "authenticated", "", "", "").
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(stored))

	err = store.Insert(context.Background(), &share)
	assert.NoError(t, err)
	// The row's timestamp comes back on the caller's share (#1511).
	assert.Equal(t, stored, share.CreatedAt)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreGetByToken(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	now := time.Now()

	rows := sqlmock.NewRows([]string{
		"id", "asset_id", "collection_id", "prompt_id", "token", "created_by", "shared_with_user_id", "shared_with_email",
		"expires_at", "revoked", "hide_expiration", "notice_text", "access_count", "last_accessed_at", "created_at", "permission", "origin", "access_mode", "posted_to", "shared_with_persona",
	}).AddRow("share1", "abc123", nil, nil, "tok123", "user1", nil, nil, nil, false, false, portaldomain.DefaultNoticeText, 5, now, now, "viewer", "explicit", "authenticated", "", "")

	mock.ExpectQuery("SELECT .+ FROM portal_shares WHERE token").
		WithArgs("tok123").
		WillReturnRows(rows)

	share, err := store.GetByToken(context.Background(), "tok123")
	require.NoError(t, err)
	assert.Equal(t, "share1", share.ID)
	assert.Equal(t, 5, share.AccessCount)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListByAsset(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	now := time.Now()

	rows := sqlmock.NewRows([]string{
		"id", "asset_id", "collection_id", "prompt_id", "token", "created_by", "shared_with_user_id", "shared_with_email",
		"expires_at", "revoked", "hide_expiration", "notice_text", "access_count", "last_accessed_at", "created_at", "permission", "origin", "access_mode", "posted_to", "shared_with_persona",
	}).AddRow("share1", "abc123", nil, nil, "tok1", "user1", nil, nil, nil, false, false, portaldomain.DefaultNoticeText, 0, nil, now, "viewer", "explicit", "authenticated", "", "")

	mock.ExpectQuery("SELECT .+ FROM portal_shares WHERE asset_id").
		WithArgs("abc123").
		WillReturnRows(rows)

	shares, err := store.ListByAsset(context.Background(), "abc123")
	require.NoError(t, err)
	assert.Len(t, shares, 1)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListByAssetAllFields(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	rows := sqlmock.NewRows([]string{
		"id", "asset_id", "collection_id", "prompt_id", "token", "created_by", "shared_with_user_id", "shared_with_email",
		"expires_at", "revoked", "hide_expiration", "notice_text", "access_count", "last_accessed_at", "created_at", "permission", "origin", "access_mode", "posted_to", "shared_with_persona",
	}).AddRow("share1", "abc123", nil, nil, "tok1", "user1", "user2", "user2@example.com", expires, false, true, "Custom notice", 3, now, now, "editor", "explicit", "restricted", "", "")

	mock.ExpectQuery("SELECT .+ FROM portal_shares WHERE asset_id").
		WithArgs("abc123").
		WillReturnRows(rows)

	shares, err := store.ListByAsset(context.Background(), "abc123")
	require.NoError(t, err)
	require.Len(t, shares, 1)
	assert.Equal(t, "user2", shares[0].SharedWithUserID)
	assert.Equal(t, "user2@example.com", shares[0].SharedWithEmail)
	assert.NotNil(t, shares[0].ExpiresAt)
	assert.NotNil(t, shares[0].LastAccessedAt)
	assert.True(t, shares[0].HideExpiration)
	assert.Equal(t, 3, shares[0].AccessCount)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreRevoke(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectExec("UPDATE portal_shares SET revoked").
		WithArgs("share1", "lena@example.com").
		WillReturnResult(sqlmock.NewResult(0, 1))

	err = store.Revoke(savedat.ActingAs(context.Background(), "lena@example.com"), "share1")
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreGetUserAssetPermissionViaCollection(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close() //nolint:errcheck // test cleanup

		store := NewPostgresShareStore(db)

		mock.ExpectQuery("SELECT ps.permission FROM portal_shares").
			WithArgs("asset-1", "user-1", "user@example.com", "").
			WillReturnRows(sqlmock.NewRows([]string{"permission"}).AddRow("editor"))

		perm, err := store.GetUserAssetPermissionViaCollection(context.Background(), "asset-1", "user-1", "user@example.com")
		assert.NoError(t, err)
		assert.Equal(t, portaldomain.SharePermission("editor"), perm)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("not_found", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close() //nolint:errcheck // test cleanup

		store := NewPostgresShareStore(db)

		mock.ExpectQuery("SELECT ps.permission FROM portal_shares").
			WithArgs("asset-1", "user-1", "user@example.com", "").
			WillReturnError(sql.ErrNoRows)

		perm, err := store.GetUserAssetPermissionViaCollection(context.Background(), "asset-1", "user-1", "user@example.com")
		assert.Error(t, err)
		assert.Equal(t, portaldomain.SharePermission(""), perm)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestPostgresShareStoreRevokeIdempotent(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectExec("UPDATE portal_shares SET revoked").
		WithArgs("missing", "").
		WillReturnResult(sqlmock.NewResult(0, 0))

	err = store.Revoke(context.Background(), "missing")
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreIncrementAccess(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectExec("UPDATE portal_shares SET access_count").
		WillReturnResult(sqlmock.NewResult(0, 1))

	err = store.IncrementAccess(context.Background(), "share1")
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// --- Error path tests ---

func TestPostgresAssetStoreInsertError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("INSERT INTO portal_assets").
		WillReturnError(fmt.Errorf("db error"))

	err = store.Insert(context.Background(), portaldomain.Asset{
		Tags: []string{}, Provenance: portaldomain.Provenance{},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "inserting asset")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreListCountError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectQuery("SELECT COUNT").WillReturnError(fmt.Errorf("db error"))

	_, _, err = store.List(context.Background(), portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner("user1", "")})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "counting assets")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreListQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery("SELECT .+ FROM portal_assets").WillReturnError(fmt.Errorf("db error"))

	_, _, err = store.List(context.Background(), portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner("user1", "")})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "querying assets")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreListWithOffset(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	tags, _ := json.Marshal([]string{})
	prov, _ := json.Marshal(portaldomain.Provenance{})

	dataRows := sqlmock.NewRows([]string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
	}).AddRow(
		"abc123", "user1", "", "Test", "", "text/html", "portal", "key1",
		"", "", 0, 0, 0, "", 0, int64(100), tags, prov, "", 1, time.Now(), time.Now(), nil, "", nil, 0, 0, nil, nil,
	)
	mock.ExpectQuery("SELECT .+ FROM portal_assets").WillReturnRows(dataRows)

	// populateCollections query
	mock.ExpectQuery("SELECT ci.asset_id").WillReturnRows(
		sqlmock.NewRows([]string{"asset_id", "id", "name"}),
	)

	assets, _, err := store.List(context.Background(), portaldomain.AssetFilter{
		Owner: portaldomain.NewAssetOwner("user1", ""), Offset: 10, Limit: 5,
	})
	require.NoError(t, err)
	assert.Len(t, assets, 1)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreListFilterByTag(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT .+ FROM portal_assets").WillReturnRows(
		sqlmock.NewRows([]string{
			"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
			"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
		}),
	)

	assets, _, err := store.List(context.Background(), portaldomain.AssetFilter{Tag: "dashboard"})
	require.NoError(t, err)
	assert.Empty(t, assets)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreListFilterByContentType(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT .+ FROM portal_assets").WillReturnRows(
		sqlmock.NewRows([]string{
			"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
			"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
		}),
	)

	assets, _, err := store.List(context.Background(), portaldomain.AssetFilter{ContentType: "text/html"})
	require.NoError(t, err)
	assert.Empty(t, assets)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreListFilterBySearch(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT .+ FROM portal_assets").WillReturnRows(
		sqlmock.NewRows([]string{
			"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
			"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
		}),
	)

	assets, _, err := store.List(context.Background(), portaldomain.AssetFilter{Search: "dashboard"})
	require.NoError(t, err)
	assert.Empty(t, assets)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreUpdateExecError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets").
		WillReturnError(fmt.Errorf("db error"))

	name := "x"
	err = store.Update(context.Background(), "abc123", portaldomain.AssetUpdate{Name: &name})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "updating asset")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreSoftDeleteExecError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)

	mock.ExpectExec("UPDATE portal_assets SET deleted_at").
		WillReturnError(fmt.Errorf("db error"))

	err = store.SoftDelete(context.Background(), "abc123")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "soft-deleting asset")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreInsertError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectQuery("INSERT INTO portal_shares").
		WillReturnError(fmt.Errorf("db error"))

	err = store.Insert(context.Background(), &portaldomain.Share{ID: "s1", AssetID: "a1", Token: "t1"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "inserting share")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListByAssetError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectQuery("SELECT .+ FROM portal_shares WHERE asset_id").
		WillReturnError(fmt.Errorf("db error"))

	_, err = store.ListByAsset(context.Background(), "abc123")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "querying shares")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreRevokeExecError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectExec("UPDATE portal_shares SET revoked").
		WillReturnError(fmt.Errorf("db error"))

	err = store.Revoke(context.Background(), "share1")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "revoking share")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreIncrementAccessError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectExec("UPDATE portal_shares SET access_count").
		WillReturnError(fmt.Errorf("db error"))

	err = store.IncrementAccess(context.Background(), "share1")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "incrementing access count")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreGetByID(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	now := time.Now()

	rows := sqlmock.NewRows([]string{
		"id", "asset_id", "collection_id", "prompt_id", "token", "created_by", "shared_with_user_id", "shared_with_email",
		"expires_at", "revoked", "hide_expiration", "notice_text", "access_count", "last_accessed_at", "created_at", "permission", "origin", "access_mode", "posted_to", "shared_with_persona",
	}).AddRow("share1", "abc123", nil, nil, "tok123", "user1", "shareduser", nil, nil, false, false, portaldomain.DefaultNoticeText, 0, nil, now, "viewer", "explicit", "authenticated", "", "")

	mock.ExpectQuery("SELECT .+ FROM portal_shares WHERE id").
		WithArgs("share1").
		WillReturnRows(rows)

	share, err := store.GetByID(context.Background(), "share1")
	require.NoError(t, err)
	assert.Equal(t, "share1", share.ID)
	assert.Equal(t, "shareduser", share.SharedWithUserID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreGetByIDNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectQuery("SELECT .+ FROM portal_shares WHERE id").
		WithArgs("missing").
		WillReturnError(fmt.Errorf("sql: no rows in result set"))

	_, err = store.GetByID(context.Background(), "missing")
	assert.Error(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListSharedWithUser(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	now := time.Now()

	tags, _ := json.Marshal([]string{"chart"})
	prov, _ := json.Marshal(portaldomain.Provenance{SessionID: "sess1"})

	// Count query
	mock.ExpectQuery("SELECT COUNT").
		WithArgs("user2", "", "").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	// Select query
	dataRows := sqlmock.NewRows([]string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key",
		"share_id", "created_by", "share_created_at", "permission", "shared_with_persona",
	}).AddRow(
		"abc123", "user1", "user1@example.com", "Shared Asset", "desc", "text/html", "portal", "key1",
		"", "", 0, 0, 0, "", 0, int64(512), tags, prov, "sess1", 1, now, now, nil, "",
		"share1", "user1", now, "viewer", "",
	)

	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").
		WithArgs("user2", "", 10, 0, "").
		WillReturnRows(dataRows)

	results, total, err := store.ListSharedWithUser(context.Background(), "user2", "", 10, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	require.Len(t, results, 1)
	assert.Equal(t, "abc123", results[0].Asset.ID)
	assert.Equal(t, "share1", results[0].ShareID)
	assert.Equal(t, "user1", results[0].SharedBy)
	assert.Equal(t, []string{"chart"}, results[0].Asset.Tags)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListSharedWithUserCountError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectQuery("SELECT COUNT").
		WithArgs("user2", "", "").
		WillReturnError(fmt.Errorf("db error"))

	_, _, err = store.ListSharedWithUser(context.Background(), "user2", "", 10, 0)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "counting shared assets")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListSharedWithUserQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectQuery("SELECT COUNT").
		WithArgs("user2", "", "").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").
		WithArgs("user2", "", 10, 0, "").
		WillReturnError(fmt.Errorf("db error"))

	_, _, err = store.ListSharedWithUser(context.Background(), "user2", "", 10, 0)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "querying shared assets")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListSharedWithUserDefaults(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	// Count query
	mock.ExpectQuery("SELECT COUNT").
		WithArgs("user2", "", "").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	// Select query — limit defaults to 50, offset 0
	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").
		WithArgs("user2", "", portaldomain.DefaultLimit, 0, "").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
			"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key",
			"share_id", "created_by", "share_created_at", "permission",
		}))

	results, total, err := store.ListSharedWithUser(context.Background(), "user2", "", 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 0, total)
	assert.Empty(t, results)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListSharedWithUserMaxLimit(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectQuery("SELECT COUNT").
		WithArgs("user2", "", "").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").
		WithArgs("user2", "", portaldomain.MaxLimit, 0, "").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
			"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key",
			"share_id", "created_by", "share_created_at", "permission",
		}))

	results, _, err := store.ListSharedWithUser(context.Background(), "user2", "", 9999, 0)
	require.NoError(t, err)
	assert.Empty(t, results)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreInsertWithSharedWithUser(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	share := portaldomain.Share{
		ID:               "share1",
		AssetID:          "abc123",
		Token:            "tok123",
		CreatedBy:        "user1",
		SharedWithUserID: "user2",
	}

	mock.ExpectQuery("INSERT INTO portal_shares").
		WithArgs(share.ID, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), share.Token, share.CreatedBy, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), share.HideExpiration, share.NoticeText, "viewer", "explicit", "restricted", "", "", "").
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(time.Now()))

	err = store.Insert(context.Background(), &share)
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreGetByTokenNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectQuery("SELECT .+ FROM portal_shares WHERE token").
		WithArgs("missing").
		WillReturnError(fmt.Errorf("sql: no rows in result set"))

	_, err = store.GetByToken(context.Background(), "missing")
	assert.Error(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreGetByTokenWithExpiration(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	rows := sqlmock.NewRows([]string{
		"id", "asset_id", "collection_id", "prompt_id", "token", "created_by", "shared_with_user_id", "shared_with_email",
		"expires_at", "revoked", "hide_expiration", "notice_text", "access_count", "last_accessed_at", "created_at", "permission", "origin", "access_mode", "posted_to", "shared_with_persona",
	}).AddRow("share1", "abc123", nil, nil, "tok123", "user1", nil, nil, expires, false, false, portaldomain.DefaultNoticeText, 0, nil, now, "viewer", "explicit", "authenticated", "", "")

	mock.ExpectQuery("SELECT .+ FROM portal_shares WHERE token").
		WithArgs("tok123").
		WillReturnRows(rows)

	share, err := store.GetByToken(context.Background(), "tok123")
	require.NoError(t, err)
	assert.NotNil(t, share.ExpiresAt)
	assert.Nil(t, share.LastAccessedAt)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAssetStoreGetWithDeletedAt(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	now := time.Now()
	deletedAt := now.Add(-1 * time.Hour)

	tags, _ := json.Marshal([]string{})
	prov, _ := json.Marshal(portaldomain.Provenance{})

	rows := sqlmock.NewRows([]string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id", "current_version", "created_at", "updated_at", "deleted_at", "idempotency_key", "max_versions", "released_version", "published_version", "status", "verification",
	}).AddRow(
		"abc123", "user1", "", "Test", "desc", "text/html", "portal", "key1",
		"", "", 0, 0, 0, "", 0, int64(512), tags, prov, "sess1", 1, now, now, deletedAt, "", nil, 0, 0, nil, nil,
	)

	mock.ExpectQuery("SELECT .+ FROM portal_assets WHERE id").
		WithArgs("abc123").
		WillReturnRows(rows)

	asset, err := store.Get(context.Background(), "abc123")
	require.NoError(t, err)
	assert.NotNil(t, asset.DeletedAt)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// --- ListActiveShareSummaries tests ---

func TestPostgresShareStoreListActiveShareSummaries(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	rows := sqlmock.NewRows([]string{"asset_id", "has_user_share", "has_public_link"}).
		AddRow("a1", true, false).
		AddRow("a2", false, true)

	mock.ExpectQuery("SELECT asset_id").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(rows)

	result, err := store.ListActiveShareSummaries(context.Background(), []string{"a1", "a2", "a3"})
	require.NoError(t, err)
	assert.Len(t, result, 2)
	assert.True(t, result["a1"].HasUserShare)
	assert.False(t, result["a1"].HasPublicLink)
	assert.False(t, result["a2"].HasUserShare)
	assert.True(t, result["a2"].HasPublicLink)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListActiveShareSummariesEmpty(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	result, err := store.ListActiveShareSummaries(context.Background(), []string{})
	require.NoError(t, err)
	assert.Empty(t, result)
	// No query should be executed for empty input
}

func TestPostgresShareStoreListActiveShareSummariesQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	mock.ExpectQuery("SELECT asset_id").
		WithArgs(sqlmock.AnyArg()).
		WillReturnError(fmt.Errorf("db error"))

	_, err = store.ListActiveShareSummaries(context.Background(), []string{"a1"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "querying asset share summaries")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListActiveShareSummariesScanError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	// Return a row with wrong column type to trigger scan error
	rows := sqlmock.NewRows([]string{"asset_id", "has_user_share", "has_public_link"}).
		AddRow("a1", "not-a-bool", false)

	mock.ExpectQuery("SELECT asset_id").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(rows)

	_, err = store.ListActiveShareSummaries(context.Background(), []string{"a1"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "scanning asset share summary row")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListActiveShareSummariesRowsErr(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)

	rows := sqlmock.NewRows([]string{"asset_id", "has_user_share", "has_public_link"}).
		AddRow("a1", true, false).
		RowError(0, fmt.Errorf("row iteration error"))

	mock.ExpectQuery("SELECT asset_id").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(rows)

	_, err = store.ListActiveShareSummaries(context.Background(), []string{"a1"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "iterating asset share summary rows")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreInsertPrompt(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	share := portaldomain.Share{ID: "s1", PromptID: "p1", Token: "tok1", CreatedBy: "alice@example.com", SharedWithEmail: "bob@example.com", Permission: "viewer"}

	mock.ExpectQuery("INSERT INTO portal_shares").
		WithArgs("s1", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "tok1", "alice@example.com", sqlmock.AnyArg(), sqlmock.AnyArg(), "bob@example.com", false, "", "viewer", "explicit", "restricted", "", "", "").
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(time.Now()))

	require.NoError(t, store.Insert(context.Background(), &share))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListByPrompt(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	now := time.Now()
	rows := sqlmock.NewRows([]string{
		"id", "asset_id", "collection_id", "prompt_id", "token", "created_by", "shared_with_user_id", "shared_with_email",
		"expires_at", "revoked", "hide_expiration", "notice_text", "access_count", "last_accessed_at", "created_at", "permission", "origin", "access_mode", "posted_to", "shared_with_persona",
	}).AddRow("s1", nil, nil, "p1", "tok1", "alice@example.com", nil, "bob@example.com", nil, false, false, "", 0, nil, now, "viewer", "explicit", "authenticated", "", "")

	mock.ExpectQuery("SELECT .+ FROM portal_shares WHERE prompt_id").
		WithArgs("p1").
		WillReturnRows(rows)

	shares, err := store.ListByPrompt(context.Background(), "p1")
	require.NoError(t, err)
	require.Len(t, shares, 1)
	assert.Equal(t, "p1", shares[0].PromptID)
	assert.Equal(t, "bob@example.com", shares[0].SharedWithEmail)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListSharedPromptsWithUser(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	now := time.Now()
	rows := sqlmock.NewRows([]string{"prompt_id", "id", "created_by", "created_at", "permission", "shared_with_persona"}).
		AddRow("p1", "s1", "alice@example.com", now, "viewer", "finance")

	mock.ExpectQuery("SELECT prompt_id, id, created_by, created_at, permission, shared_with_persona FROM portal_shares").
		WithArgs("", "bob@example.com", "").
		WillReturnRows(rows)

	refs, err := store.ListSharedPromptsWithUser(context.Background(), "", "bob@example.com")
	require.NoError(t, err)
	require.Len(t, refs, 1)
	assert.Equal(t, "p1", refs[0].PromptID)
	assert.Equal(t, "alice@example.com", refs[0].SharedBy)
	assert.Equal(t, portaldomain.SharePermission("viewer"), refs[0].Permission)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// The asset list's ordering is the caller's choice, resolved against the
// allowlist before it is spliced into SQL. These assert the clause that
// actually reaches Postgres, since that splice is the only place an unchecked
// column could land.
func TestPostgresAssetStoreListOrdering(t *testing.T) {
	tests := []struct {
		name      string
		filter    portaldomain.AssetFilter
		wantOrder string
	}{
		{
			name:      "defaults to most recently touched",
			filter:    portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner("user1", "")},
			wantOrder: "ORDER BY updated_at DESC, id DESC",
		},
		{
			name:      "name ascending",
			filter:    portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner("user1", ""), SortBy: "name", SortDir: portaldomain.SortAsc},
			wantOrder: "ORDER BY name ASC, id ASC",
		},
		{
			name:      "size descending",
			filter:    portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner("user1", ""), SortBy: "size_bytes", SortDir: portaldomain.SortDesc},
			wantOrder: "ORDER BY size_bytes DESC, id DESC",
		},
		{
			name:      "an unlisted column orders by the default instead",
			filter:    portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner("user1", ""), SortBy: "s3_key"},
			wantOrder: "ORDER BY updated_at DESC, id DESC",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close() //nolint:errcheck // test cleanup

			store := NewPostgresAssetStore(db, nil)
			mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectQuery(tc.wantOrder).WillReturnRows(sqlmock.NewRows([]string{
				"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
				"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version", "size_bytes", "tags", "provenance", "session_id",
				"current_version", "created_at", "updated_at", "deleted_at", "idempotency_key",
			}))

			_, _, err = store.List(context.Background(), tc.filter)
			require.NoError(t, err)
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// The append passes one capture as a JSON array so the statement can
// concatenate it onto whatever the row already holds, and reports a row that
// is not there rather than silently writing nothing. (What the jsonb
// expression itself does to an empty, legacy, or malformed provenance column
// is covered against real Postgres in provenance_realdb_integration_test.go.)
func TestPostgresAssetStoreAppendProvenanceCapture(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	capture := portaldomain.ProvenanceCapture{
		Tool: "save_asset", Version: 1, EventIDs: []string{"evt-1"},
		Calls: []portaldomain.ProvenanceCall{{EventID: "evt-1", Kind: portaldomain.ProvenanceKindSQL}},
	}

	sent := &capturedJSON{}
	mock.ExpectExec("UPDATE portal_assets").
		WithArgs(sent, "abc123").
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, store.AppendProvenanceCapture(context.Background(), "abc123", capture))
	assert.NoError(t, mock.ExpectationsWereMet())

	var decoded []portaldomain.ProvenanceCapture
	require.NoError(t, json.Unmarshal(sent.value, &decoded),
		"the capture is sent as a one-element array so the statement can concatenate it")
	require.Len(t, decoded, 1)
	assert.Equal(t, []string{"evt-1"}, decoded[0].EventIDs)
	assert.Equal(t, "save_asset", decoded[0].Tool)
}

// capturedJSON matches any bound argument while keeping a copy of it, so a
// test can assert what was actually sent to the database.
type capturedJSON struct{ value []byte }

func (c *capturedJSON) Match(v driver.Value) bool {
	b, ok := v.([]byte)
	if !ok {
		return false
	}
	c.value = append([]byte(nil), b...)
	return true
}

func TestPostgresAssetStoreAppendProvenanceCaptureMissingRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	mock.ExpectExec("UPDATE portal_assets").
		WithArgs(sqlmock.AnyArg(), "gone").
		WillReturnResult(sqlmock.NewResult(0, 0))

	err = store.AppendProvenanceCapture(context.Background(), "gone", portaldomain.ProvenanceCapture{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestPostgresAssetStoreAppendProvenanceCaptureExecError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresAssetStore(db, nil)
	mock.ExpectExec("UPDATE portal_assets").
		WithArgs(sqlmock.AnyArg(), "abc123").
		WillReturnError(errors.New("connection reset"))

	err = store.AppendProvenanceCapture(context.Background(), "abc123", portaldomain.ProvenanceCapture{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "appending provenance capture")
}

// One polymorphic query serves all three artifact kinds (#1278): portal_shares
// carries asset_id, collection_id and prompt_id on the same row, so the
// session-start notice digest asks once rather than three times.
func TestPostgresShareStoreListSharedWithUserSince(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	since := time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC)
	sharedAt := since.Add(time.Hour)

	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").
		WithArgs("user2", "user2@example.com", since, 10, "").
		WillReturnRows(sqlmock.NewRows([]string{
			"share_id", "target_type", "target_id", "target_name", "shared_by", "shared_at", "permission",
		}).
			AddRow("share1", "asset", "abc123", "Q3 revenue", "owner@example.com", sharedAt, "viewer").
			AddRow("share2", "prompt", "p-1", "Daily report", "lead@example.com", sharedAt, "editor"))

	refs, err := NewPostgresShareStore(db).ListSharedWithUserSince(
		context.Background(), "user2", "user2@example.com", since, 10)
	require.NoError(t, err)
	require.Len(t, refs, 2)
	assert.Equal(t, portaldomain.SharedTargetRef{
		ShareID: "share1", TargetType: "asset", TargetID: "abc123", TargetName: "Q3 revenue",
		SharedBy: "owner@example.com", SharedAt: sharedAt, Permission: portaldomain.PermissionViewer,
	}, refs[0])
	assert.Equal(t, "prompt", refs[1].TargetType)
	assert.Equal(t, portaldomain.PermissionEditor, refs[1].Permission)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListSharedWithUserSinceClampsThePage(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	since := time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC)
	store := NewPostgresShareStore(db)

	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").
		WithArgs("user2", "", since, portaldomain.DefaultLimit, "").
		WillReturnRows(sqlmock.NewRows([]string{
			"share_id", "target_type", "target_id", "target_name", "shared_by", "shared_at", "permission",
		}))
	_, err = store.ListSharedWithUserSince(context.Background(), "user2", "", since, 0)
	require.NoError(t, err)

	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").
		WithArgs("user2", "", since, portaldomain.MaxLimit, "").
		WillReturnRows(sqlmock.NewRows([]string{
			"share_id", "target_type", "target_id", "target_name", "shared_by", "shared_at", "permission",
		}))
	_, err = store.ListSharedWithUserSince(context.Background(), "user2", "", since, portaldomain.MaxLimit+1)
	require.NoError(t, err)

	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresShareStoreListSharedWithUserSinceErrors(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresShareStore(db)
	since := time.Now()

	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").WillReturnError(errors.New("db error"))
	_, err = store.ListSharedWithUserSince(context.Background(), "user2", "", since, 10)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "querying shares since")

	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").
		WillReturnRows(sqlmock.NewRows([]string{
			"share_id", "target_type", "target_id", "target_name", "shared_by", "shared_at", "permission",
		}).AddRow("share1", "asset", "abc123", "Q3 revenue", "owner@example.com", "not-a-time", "viewer"))
	_, err = store.ListSharedWithUserSince(context.Background(), "user2", "", since, 10)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "scanning share since row")

	// A cursor that fails partway through must surface, not silently return the
	// rows read so far as if they were the whole set.
	mock.ExpectQuery("SELECT .+ FROM portal_shares ps").
		WillReturnRows(sqlmock.NewRows([]string{
			"share_id", "target_type", "target_id", "target_name", "shared_by", "shared_at", "permission",
		}).
			AddRow("share1", "asset", "abc123", "Q3 revenue", "owner@example.com", since, "viewer").
			RowError(0, errors.New("connection lost mid-read")))
	_, err = store.ListSharedWithUserSince(context.Background(), "user2", "", since, 10)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "iterating share since rows")

	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresShareStoreGetUserCollectionPermissions reads a page's
// permissions in one statement (#2740); an empty page reads nothing.
func TestPostgresShareStoreGetUserCollectionPermissions(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := &postgresShareStore{db: db}

	empty, err := store.GetUserCollectionPermissions(context.Background(), nil, "u1", "u1@example.com")
	require.NoError(t, err)
	assert.Empty(t, empty)

	mock.ExpectQuery(`SELECT DISTINCT ON \(collection_id\) collection_id, permission FROM portal_shares`).
		WillReturnRows(sqlmock.NewRows([]string{"collection_id", "permission"}).AddRow("c1", "editor").AddRow("c2", "viewer"))
	got, err := store.GetUserCollectionPermissions(context.Background(), []string{"c1", "c2", "c3"}, "u1", "u1@example.com")
	require.NoError(t, err)
	assert.Equal(t, map[string]portaldomain.SharePermission{"c1": portaldomain.PermissionEditor, "c2": portaldomain.PermissionViewer}, got)

	mock.ExpectQuery(`SELECT DISTINCT ON`).WillReturnError(assert.AnError)
	_, err = store.GetUserCollectionPermissions(context.Background(), []string{"c1"}, "u1", "")
	require.Error(t, err)

	mock.ExpectQuery(`SELECT DISTINCT ON`).WillReturnRows(sqlmock.NewRows([]string{"collection_id"}).AddRow("c1"))
	_, err = store.GetUserCollectionPermissions(context.Background(), []string{"c1"}, "u1", "")
	require.Error(t, err, "a row that does not scan")

	mock.ExpectQuery(`SELECT DISTINCT ON`).WillReturnRows(sqlmock.NewRows([]string{"collection_id", "permission"}).AddRow("c1", "editor").RowError(0, assert.AnError))
	_, err = store.GetUserCollectionPermissions(context.Background(), []string{"c1"}, "u1", "")
	require.Error(t, err, "a cut read")
	require.NoError(t, mock.ExpectationsWereMet())
}

// CollectionsGrantingAsset lists the collections whose share opens an asset
// to a person, read from the same predicate the permission lookup reads.
func TestPostgresShareStoreCollectionsGrantingAsset(t *testing.T) {
	ctx := context.Background()
	t.Run("found", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close() //nolint:errcheck // test cleanup
		mock.ExpectQuery(regexp.QuoteMeta("SELECT DISTINCT ps.collection_id FROM portal_shares ps")).
			WithArgs("asset-1", "user-1", "user@example.com", "finance").
			WillReturnRows(sqlmock.NewRows([]string{"collection_id"}).AddRow("c1").AddRow("c2"))
		got, err := (&postgresShareStore{db: db}).CollectionsGrantingAsset(portaldomain.WithCallerPersona(ctx, "finance"), "asset-1", "user-1", "user@example.com")
		require.NoError(t, err)
		assert.Equal(t, []string{"c1", "c2"}, got)
	})
	t.Run("none is empty, never nil", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close() //nolint:errcheck // test cleanup
		mock.ExpectQuery("SELECT DISTINCT ps.collection_id").WillReturnRows(sqlmock.NewRows([]string{"collection_id"}))
		got, err := (&postgresShareStore{db: db}).CollectionsGrantingAsset(ctx, "a", "u", "")
		require.NoError(t, err)
		assert.Equal(t, []string{}, got)
	})
	for name, rows := range map[string]func(sqlmock.Sqlmock){
		"query": func(m sqlmock.Sqlmock) { m.ExpectQuery("SELECT DISTINCT").WillReturnError(errors.New("down")) },
		"scan": func(m sqlmock.Sqlmock) {
			m.ExpectQuery("SELECT DISTINCT").WillReturnRows(sqlmock.NewRows([]string{"a", "b"}).AddRow("c", "d"))
		},
		"rows": func(m sqlmock.Sqlmock) {
			m.ExpectQuery("SELECT DISTINCT").WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow("c").RowError(0, errors.New("cut")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close() //nolint:errcheck // test cleanup
			rows(mock)
			_, err = (&postgresShareStore{db: db}).CollectionsGrantingAsset(ctx, "a", "u", "")
			require.Error(t, err)
		})
	}
}
