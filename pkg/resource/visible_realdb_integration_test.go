//go:build integration

package resource

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestSiteTimes_RealDB is #3253 against a real PostgreSQL: the times go in
// with each write that takes them, leave the search index alone when they are
// all that changes, and are kept in order whoever writes.
func TestSiteTimes_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	pg, ok := NewPostgresStore(db).(*postgresStore)
	require.True(t, ok)
	from := time.Date(2027, 3, 1, 8, 0, 0, 123456000, time.UTC)
	res := Resource{
		ID: "r1", Scope: ScopeGlobal, Path: "posts", Filename: "a.json", DisplayName: "A", Description: "d", MIMEType: "application/json",
		S3Key: "k", URI: "mcp://global/posts/a.json", UploaderSub: "u", UploaderEmail: "u@example.com", VisibleFrom: &from,
	}
	require.NoError(t, pg.Insert(ctx, res))
	read := func() *Resource {
		got, err := pg.Get(ctx, "r1")
		require.NoError(t, err)
		return got
	}
	assert.Equal(t, &from, read().VisibleFrom)
	assert.Nil(t, read().VisibleUntil)

	_, err := db.ExecContext(ctx, `UPDATE resources SET embedding_model = 'm' WHERE id = 'r1'`)
	require.NoError(t, err)
	deps := Deps{Store: pg, URIScheme: "mcp"}
	until := "2027-03-02T00:00:00Z"
	stale := *read()
	require.NoError(t, UpdateFields(ctx, deps, &Claims{}, &stale, Update{VisibleUntil: &until}))
	assert.Equal(t, until, read().VisibleUntil.Format(time.RFC3339))
	var model string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT embedding_model FROM resources WHERE id = 'r1'`).Scan(&model))
	assert.Equal(t, "m", model, "a time is nothing search reads")

	late := "2027-04-01T00:00:00Z"
	err = UpdateFields(ctx, deps, &Claims{}, &stale, Update{VisibleFrom: &late})
	require.Error(t, err, "the end another writer set stands")
	assert.True(t, isInvalid(err), "%v", err)

	none := ""
	times, err := parseTimes(read(), siteTimes{From: &none})
	require.NoError(t, err)
	require.NoError(t, pg.Move(ctx, []Move{{ID: "r1", Scope: ScopeGlobal, Path: "news", URI: "mcp://global/news/a.json", FromURI: res.URI, Times: times}}))
	got := read()
	assert.Equal(t, "news", got.Path)
	assert.Nil(t, got.VisibleFrom)
	assert.NotNil(t, got.VisibleUntil)
}
