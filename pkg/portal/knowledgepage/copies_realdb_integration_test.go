//go:build integration

package knowledgepage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// A page that cites a table under a connection that no longer sees it is
// stored citing the live entry, and one stored before that is still found from
// it (#3039).
func TestCitationsFollowALiveEntry_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := &postgresStore{db: sharedtx.Over(db)}
	ctx := context.Background()
	const (
		retiredColumn = "mcp:column:(trino,analytics,sales.public.orders,id)"
		liveColumn    = "mcp:column:(trino,warehouse,sales.public.orders,id)"
	)
	put := func(connection, removed string) {
		_, err := db.ExecContext(ctx, `WITH d AS (
			INSERT INTO catalog_entities (kind, reference, connection_kind, connection_name, path, name, removed_at)
			VALUES ('dataset', 'mcp:dataset:(trino,' || $1 || ',sales.public.orders)', 'trino', $1, 'sales.public.orders', 'orders', `+removed+`)
			RETURNING id)
			INSERT INTO catalog_entities (kind, reference, connection_kind, connection_name, path, column_name, name, parent_id)
			SELECT 'column', 'mcp:column:(trino,' || $1 || ',sales.public.orders,id)', 'trino', $1, 'sales.public.orders', 'id', 'id', id FROM d`, connection)
		require.NoError(t, err)
	}
	put("analytics", "NOW()")
	put("warehouse", "NULL")
	page := func(slug string) string {
		p := Page{ID: NewID(), Slug: slug, Title: slug, Body: "b", CreatedBy: "a@example.com"}
		require.NoError(t, store.Insert(ctx, p))
		return p.ID
	}

	// Stored before the citation followed anything.
	before := page("before")
	require.NoError(t, store.AddEntityRefs(ctx, before, append(cites(retiredOrders), cites(retiredColumn)...)))

	withCopies(t, CatalogCopies{
		Live: func(_ context.Context, reference string) (string, error) {
			return map[string]string{retiredOrders: liveOrders, retiredColumn: liveColumn}[reference], nil
		},
		Elsewhere: func(reference string) []string {
			return map[string][]string{liveOrders: {retiredOrders}, liveColumn: {retiredColumn}}[reference]
		},
	})
	after := page("after")
	require.NoError(t, store.ReplaceEntityRefsBySource(ctx, after, RefSourceInline, append(cites(retiredOrders), cites(liveOrders)...)))
	refs, err := store.ListEntityRefs(ctx, after)
	require.NoError(t, err)
	require.Len(t, refs, 1, "both names are one citation")
	assert.Equal(t, liveOrders, refs[0].EntityURN)

	citing := func(urn string) []string {
		pages, err := store.ListPagesReferencing(ctx, cites(urn)[0])
		require.NoError(t, err)
		out := []string{}
		for _, p := range pages {
			out = append(out, p.Slug)
		}
		return out
	}
	assert.Equal(t, []string{"after", "before"}, citing(liveOrders))
	assert.Equal(t, []string{"before"}, citing(liveColumn), "a column is retired with its table")

	// Once the connection sees the table again, its entry keeps its own.
	_, err = db.ExecContext(ctx, `UPDATE catalog_entities SET removed_at = NULL WHERE reference = $1`, retiredOrders)
	require.NoError(t, err)
	assert.Equal(t, []string{"after"}, citing(liveOrders))
}
