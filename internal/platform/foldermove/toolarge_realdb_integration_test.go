//go:build integration

package foldermove

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// TestTooLarge_RealDB is #3730 against a real PostgreSQL: a folder of 100,000
// files is refused by what is in it, and each folder it names and the files
// directly in it can then be moved.
func TestTooLarge_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	seed := func(path string, n int) {
		t.Helper()
		_, err := db.ExecContext(ctx, `INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
			SELECT md5($1 || n), 'user', 'dana', $1, 'f' || n || '.txt', 'File ' || n, 'A file.', 'text/plain', 10, 'k/' || $1 || n,
			       'mcp://user/dana/' || $1 || '/f' || n || '.txt', 'dana', 'dana@example.com'
			  FROM generate_series(1, $2::int) AS n`, path, n)
		require.NoError(t, err)
	}
	seed("archive", 700)
	seed("archive/drawings", 60_000)
	seed("archive/drawings/old", 19_300)
	seed("archive/maps", MaxFiles)
	seed("archives", 5)
	// In Trash: in a library nobody has (migration 370), so never counted.
	seed("archive/gone", 3)
	_, err := db.ExecContext(ctx, `UPDATE resources SET deleted_at = now(), scope = 'user', scope_id = E'\x1ftrash' WHERE path = 'archive/gone'`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `ANALYZE resources`)
	require.NoError(t, err)

	store := resource.NewPostgresStore(db)
	mover := Mover{Deps: resource.Deps{Store: store, Folders: store.(resource.FolderStore), URIScheme: "mcp"}}
	move := func(from, to string) (*Answer, error) {
		return mover.Move(ctx, dana(), Request{From: Place{mine, from}, To: Place{mine, to}})
	}

	started := time.Now()
	_, err = move("archive", "kept")
	t.Logf("100,000 files refused in %s", time.Since(started))
	r := refused(t, err, http.StatusConflict, "700 files are in none of them")
	assert.Equal(t, &TooLarge{Files: 100_000, Limit: MaxFiles, Direct: 700, AtOnce: 500, Folders: []Inside{
		{Path: "archive/drawings", Files: 79_300}, {Path: "archive/maps", Files: MaxFiles},
	}}, r.TooLarge)

	// A folder at the limit moves in one call, and is then gone from it.
	started = time.Now()
	out, err := move("archive/maps", "kept/maps")
	require.NoError(t, err)
	t.Logf("%d files moved in %s", out.Files, time.Since(started))
	assert.Equal(t, MaxFiles, out.Files)
	_, err = move("archive", "kept/archive")
	r = refused(t, err, http.StatusConflict, "drawings (79300 files, more than one move carries)")
	assert.Equal(t, 80_000, r.TooLarge.Files)
	assert.Len(t, r.TooLarge.Folders, 1)
}
