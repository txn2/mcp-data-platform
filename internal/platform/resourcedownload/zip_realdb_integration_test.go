//go:build integration

package resourcedownload

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestZipLinksRealDB (#3089): a zip link of a thousand files is kept and read
// back whole, an expired one is not read, and minting the next link deletes
// every expired row.
func TestZipLinksRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	z := NewZipLinks(db)
	now := time.Now().UTC().Truncate(time.Second)

	files := make([]zipFile, MaxZipFiles)
	for i := range files {
		files[i] = zipFile{ID: fmt.Sprintf("%032x", i), Key: fmt.Sprintf("resources/u1/%d", i), Entry: fmt.Sprintf("dir/f%d.csv", i)}
	}
	live := zipLink{ID: "live", Name: "q3.zip", By: "u1", Expires: now.Add(time.Hour), Files: files}
	old := zipLink{ID: "old", Name: "q2.zip", By: "u1", Expires: now.Add(time.Minute), Files: files[:2]}
	require.NoError(t, z.save(ctx, old, now))
	require.NoError(t, z.save(ctx, live, now))

	got, found, err := z.load(ctx, "live", now)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "q3.zip", got.Name)
	assert.True(t, got.Expires.Equal(live.Expires))
	assert.Equal(t, files, got.Files)

	later := now.Add(2 * time.Minute)
	_, found, err = z.load(ctx, "old", later)
	require.NoError(t, err)
	assert.False(t, found, "an expired link is not read")
	_, found, err = z.load(ctx, "nope", now)
	require.NoError(t, err)
	assert.False(t, found)

	require.NoError(t, z.save(ctx, zipLink{ID: "next", Name: "n.zip", Expires: later.Add(time.Hour), Files: files[:1]}, later))
	var ids []string
	rows, err := db.QueryContext(ctx, `SELECT id, minted_by FROM resource_zip_links ORDER BY id`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	by := map[string]string{}
	for rows.Next() {
		var id, minted string
		require.NoError(t, rows.Scan(&id, &minted))
		ids = append(ids, id)
		by[id] = minted
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"live", "next"}, ids, "the expired row is deleted by the next mint")
	assert.Equal(t, "u1", by["live"], "who minted it is kept")
}
