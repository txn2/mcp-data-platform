//go:build integration

package resourcetrash

import (
	"context"
	"database/sql"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

type objects struct {
	gone []string
	fail string
}

func (*objects) PutObject(context.Context, string, string, []byte, string) error { return nil }

func (*objects) PutObjectStream(context.Context, string, string, io.Reader, string) (int64, error) {
	return 0, nil
}

func (*objects) GetObject(context.Context, string, string) (body []byte, contentType string, err error) {
	return nil, "", nil
}

func (o *objects) DeleteObject(_ context.Context, _, key string) error {
	if key == o.fail {
		return assert.AnError
	}
	o.gone = append(o.gone, key)
	return nil
}

var dana = resource.Claims{Sub: "sub-dana", Email: "dana@example.com"}

const address = "mcp://user/sub-dana/reports/q3/sales.csv"

func seed(t *testing.T, store resource.Store, id, uri string) resource.Resource {
	t.Helper()
	r := resource.Resource{
		ID: id, Scope: resource.ScopeUser, ScopeID: dana.Sub, Path: "reports/q3", Filename: "sales.csv", DisplayName: "Sales",
		Description: "Q3", MIMEType: "text/csv", SizeBytes: 12, S3Key: id + "/v2/sales.csv", URI: uri, Tags: []string{"finance"},
		UploaderSub: dana.Sub, UploaderEmail: dana.Email,
	}
	require.NoError(t, store.Insert(context.Background(), r))
	return r
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), q, args...)
	require.NoError(t, err)
}

func count(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(context.Background(), q, args...).Scan(&n))
	return n
}

// everywhere asserts whether a file is found by each door that reads files.
func everywhere(t *testing.T, store resource.Store, id, uri string, found bool) {
	t.Helper()
	ctx := context.Background()
	_, err := store.Get(ctx, id)
	assert.Equal(t, found, err == nil, "by id")
	_, err = store.GetByURI(ctx, uri)
	assert.Equal(t, found, err == nil, "by address")
	byID, err := store.GetByIDs(ctx, []string{id})
	require.NoError(t, err)
	assert.Equal(t, found, len(byID) == 1, "by ids")
	for _, f := range []resource.Filter{{AllScopes: true}, {Scopes: []resource.ScopeFilter{{Scope: resource.ScopeUser, ScopeID: dana.Sub}}}} {
		list, _, err := store.List(ctx, f)
		require.NoError(t, err)
		assert.Equal(t, found, slices.ContainsFunc(list, func(r resource.Resource) bool { return r.ID == id }), "in a list")
		tags, err := store.Tags(ctx, f)
		require.NoError(t, err)
		assert.Equal(t, found, slices.Contains(tags, "finance"), "its tag")
	}
	people, err := store.(resource.PeopleLister).People(ctx)
	require.NoError(t, err)
	assert.Equal(t, found, len(people) == 1 && people[0].Count == 1, "a person's library: %v", people)
}

func TestAFileGoesToTrashAndComesBackAsItWas_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	store, bin := resource.NewPostgresStore(db), New(db, &objects{}, "files")
	r := seed(t, store, "res-1", address)
	exec(t, db, `INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, uploader_email) VALUES ('res-1', 1, 'text/csv', 1, 'res-1/v1/sales.csv', 'a', 'a@example.com')`)
	exec(t, db, `INSERT INTO portal_shares (id, resource_id, token, created_by, shared_with_email) VALUES ('s', 'res-1', 't', 'a', 'lee@example.com')`)
	exec(t, db, `INSERT INTO resource_uri_aliases (uri, resource_id) VALUES ('mcp://user/sub-dana/old/sales.csv', 'res-1')`)
	before, err := store.Get(ctx, "res-1")
	require.NoError(t, err)
	everywhere(t, store, "res-1", address, true)

	require.NoError(t, bin.Put(ctx, &r, dana))
	everywhere(t, store, "res-1", address, false)
	_, err = store.GetByURI(ctx, "mcp://user/sub-dana/old/sales.csv")
	assert.True(t, resource.IsNotFound(err), "an address it had before does not answer either")
	name := "Changed"
	assert.Error(t, store.Update(ctx, "res-1", resource.Update{DisplayName: &name}), "a file in Trash is not changed")
	assert.ErrorIs(t, bin.Put(ctx, &r, dana), resource.ErrNoSuchResource, "deleting it twice")

	was, err := bin.Get(ctx, "res-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"user", dana.Sub, address}, []string{string(was.Scope), was.ScopeID, was.URI})
	assert.True(t, May(dana, was))
	assert.False(t, May(resource.Claims{Sub: "sub-lee", Email: "lee@example.com"}, was))

	exec(t, db, `DELETE FROM resource_folders`)
	_, err = bin.Restore(ctx, "res-1")
	require.NoError(t, err)
	everywhere(t, store, "res-1", address, true)
	after, err := store.Get(ctx, "res-1")
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assert.Equal(t, 2, count(t, db, `SELECT count(*) FROM resource_folders WHERE scope_id = 'sub-dana'`), "its folders are back")
	assert.Equal(t, 1, count(t, db, `SELECT count(*) FROM portal_shares WHERE resource_id = 'res-1' AND NOT revoked`))
	_, err = store.GetByURI(ctx, "mcp://user/sub-dana/old/sales.csv")
	assert.NoError(t, err)
	_, err = bin.Restore(ctx, "res-1")
	assert.ErrorIs(t, err, ErrNotInTrash)
}

func TestANewFileMayTakeTheAddress_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	store, bin := resource.NewPostgresStore(db), New(db, &objects{}, "files")
	r := seed(t, store, "res-1", address)
	require.NoError(t, bin.Put(ctx, &r, dana))
	seed(t, store, "res-2", address)
	_, err := bin.Restore(ctx, "res-1")
	require.ErrorIs(t, err, ErrAddressTaken)
	at, err := store.GetByURI(ctx, address)
	require.NoError(t, err)
	assert.Equal(t, "res-2", at.ID, "the new file is untouched")

	require.NoError(t, store.Move(ctx, []resource.Move{{ID: "res-2", Scope: resource.ScopeUser, ScopeID: dana.Sub, Path: "kept", URI: "mcp://user/sub-dana/kept/sales.csv", FromURI: address}}))
	_, err = bin.Restore(ctx, "res-1")
	require.NoError(t, err)
	at, err = store.GetByURI(ctx, address)
	require.NoError(t, err)
	assert.Equal(t, "res-1", at.ID)
}

func TestTheSweepRemovesTheOldOnesWithTheirContent_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	stored := &objects{fail: "stuck/v2/sales.csv"}
	store, bin := resource.NewPostgresStore(db), New(db, stored, "files")
	for _, id := range []string{"old", "new", "stuck", "live"} {
		r := seed(t, store, id, address+id)
		if id != "live" {
			require.NoError(t, bin.Put(ctx, &r, dana))
		}
	}
	exec(t, db, `INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, uploader_email) VALUES ('old', 1, 'text/csv', 1, 'old/v1/sales.csv', 'a', 'a@example.com')`)
	exec(t, db, `UPDATE resources SET deleted_at = NOW() - INTERVAL '31 days' WHERE id IN ('old', 'stuck')`)

	n, err := bin.Sweep(ctx, time.Now().AddDate(0, 0, -30))
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	assert.Equal(t, 3, count(t, db, `SELECT count(*) FROM resources`), "one whose content would not go keeps its record")
	assert.Contains(t, stored.gone, "old/v2/sales.csv")
	assert.Contains(t, stored.gone, "old/v1/sales.csv")
	for _, key := range stored.gone {
		assert.True(t, strings.HasPrefix(key, "old/"), key)
	}
	assert.ErrorIs(t, bin.Purge(ctx, "live"), ErrNotInTrash)
	require.NoError(t, bin.Purge(ctx, "new"))
	assert.Equal(t, 0, count(t, db, `SELECT count(*) FROM resources WHERE id = 'new'`))
}

// TestErase_RealDB: whoever may delete a file deletes it for good, with every
// version and tile; anyone else is told nothing, and content that will not go
// keeps the record, an earlier version's as well.
func TestErase_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	stored := &objects{fail: "res-1/v1/sales.csv"}
	store, bin := resource.NewPostgresStore(db), New(db, stored, "files")
	r := seed(t, store, "res-1", address)
	exec(t, db, `INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, uploader_email) VALUES ('res-1', 1, 'text/csv', 1, 'res-1/v1/sales.csv', 'a', 'a@example.com')`)
	_, there, err := bin.Erase(ctx, "res-1", dana)
	require.NoError(t, err)
	assert.False(t, there, "it is not in Trash")
	require.NoError(t, bin.Put(ctx, &r, dana))
	_, there, err = bin.Erase(ctx, "res-1", resource.Claims{Sub: "sub-lee", Email: "lee@example.com"})
	require.NoError(t, err)
	assert.False(t, there)
	assert.Empty(t, stored.gone)

	_, there, err = bin.Erase(ctx, "res-1", dana)
	require.ErrorIs(t, err, assert.AnError)
	assert.True(t, there)
	assert.Equal(t, 1, count(t, db, `SELECT count(*) FROM resources`), "an earlier version is still stored, so the file is still in Trash")
	stored.fail = ""
	gone, there, err := bin.Erase(ctx, "res-1", dana)
	require.NoError(t, err)
	assert.True(t, there)
	assert.Equal(t, address, gone.URI)
	assert.Subset(t, stored.gone, []string{"res-1/v2/sales.csv", "res-1/v1/sales.csv", resource.ThumbnailKeyFor("res-1/v1/sales.csv", resource.ThumbnailVariantDark)})
	assert.Zero(t, count(t, db, `SELECT count(*) FROM resources`)+count(t, db, `SELECT count(*) FROM resource_versions`))
}
