//go:build integration

package assetpublish

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/portal/assetstatus"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// seedVersions inserts an asset at version n with every version 1..n stored.
func seedVersions(t *testing.T, db *sql.DB, n int) string {
	t.Helper()
	ctx := context.Background()
	id := "asset_" + uuid.New().String()
	_, err := db.ExecContext(ctx, `
		INSERT INTO portal_assets
		(id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key,
		 size_bytes, tags, provenance, session_id, current_version)
		VALUES ($1, 'owner', 'owner@example.com', 'Report', '', 'text/markdown', 'portal-assets', 'k', 1, '[]', '{}', '', $2)`,
		id, n)
	require.NoError(t, err)
	for v := 1; v <= n; v++ {
		_, err = db.ExecContext(ctx, `
			INSERT INTO portal_asset_versions
			(id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes, created_by, change_summary)
			VALUES ($1, $2, $3, 'k', 'portal-assets', 'text/markdown', 1, 'owner@example.com', '')`,
			uuid.New().String(), id, v)
		require.NoError(t, err)
	}
	return id
}

func publishedOf(t *testing.T, db *sql.DB, id string) int {
	t.Helper()
	var v sql.NullInt64
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT published_version FROM portal_assets WHERE id = $1`, id).Scan(&v))
	return int(v.Int64)
}

// TestPublish_RealDB_PublishesRecordsAndStops runs the store's statements on
// the real schema: a publish writes the column and a mark event of kind
// published, which the widened CHECK admits, and stopping clears it.
func TestPublish_RealDB_PublishesRecordsAndStops(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	store := New(db)
	id := seedVersions(t, db, 5)

	got, err := store.Publish(ctx, id, 3, "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, 3, got)
	assert.Equal(t, 3, publishedOf(t, db, id))

	got, err = store.Publish(ctx, id, 0, "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, 5, got, "no version publishes the newest")

	_, err = store.Publish(ctx, id, 6, "owner@example.com")
	require.ErrorIs(t, err, ErrInvalid)

	had, err := store.Unpublish(ctx, id, "owner@example.com")
	require.NoError(t, err)
	assert.True(t, had)
	assert.Zero(t, publishedOf(t, db, id))

	events, err := assetstatus.New(db).History(ctx, id, 10)
	require.NoError(t, err)
	kinds := 0
	for _, e := range events {
		if e.Kind == KindPublished {
			kinds++
		}
	}
	assert.Equal(t, 3, kinds, "two publishes and a stop are in the asset's history")

	_, err = store.Publish(ctx, "asset_missing", 1, "x")
	require.ErrorIs(t, err, ErrNotFound)
}

// The version that was looked at is published or none is (#3584): one saved
// before, or at the same moment, is not published in its place.
func TestPublishLatest_RealDB_OnlyTheVersionThatWasLookedAt(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	store := New(db)
	id := seedVersions(t, db, 2)

	save := func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE portal_assets SET current_version = 3 WHERE id = $1`, id)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO portal_asset_versions
			(id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes, created_by, change_summary)
			VALUES ($1, $2, 3, 'k', 'portal-assets', 'text/markdown', 1, 'dana@example.com', '')`, uuid.New().String(), id)
		return err
	}
	err := testdb.Meanwhile(t, db, save, func() error {
		_, err := store.PublishLatest(ctx, id, 2, "owner@example.com")
		return err
	})
	newer, ok := errors.AsType[*basedon.NewerError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, []any{"Report", 2, 3, "dana@example.com"}, []any{newer.Of, newer.Asked, newer.Current, newer.By})
	assert.False(t, newer.At.IsZero())
	assert.Zero(t, publishedOf(t, db, id), "nothing was published")

	got, err := store.PublishLatest(ctx, id, 3, "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, 3, got)
	got, err = store.PublishLatest(ctx, id, 0, "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, 3, got, "a caller that does not say publishes the newest")
}
