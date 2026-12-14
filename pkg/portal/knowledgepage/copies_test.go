package knowledgepage

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	retiredOrders = "mcp:dataset:(trino,analytics,sales.public.orders)"
	liveOrders    = "mcp:dataset:(trino,warehouse,sales.public.orders)"
)

// withCopies installs copies for one test.
func withCopies(t *testing.T, c CatalogCopies) {
	t.Helper()
	SetCatalogCopies(c)
	t.Cleanup(func() { catalogCopies.Store(nil) })
}

func followingOrders() CatalogCopies {
	return CatalogCopies{
		Live: func(_ context.Context, reference string) (string, error) {
			if reference == retiredOrders {
				return liveOrders, nil
			}
			return "", nil
		},
		Elsewhere: func(reference string) []string {
			if reference == liveOrders {
				return []string{retiredOrders}
			}
			return nil
		},
	}
}

func cites(urn string) []EntityRef {
	return []EntityRef{{TargetType: RefTargetCatalog, EntityURN: urn}}
}

func expectCataloged(mock sqlmock.Sqlmock, connection, urn string) *sqlmock.ExpectedQuery {
	return mock.ExpectQuery("SELECT 1 FROM catalog_entities").WithArgs(urn, "dataset", "", "trino", connection)
}

func TestACitationAttachesToTheLiveEntry(t *testing.T) {
	withCopies(t, followingOrders())
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := NewPostgresStore(db)

	// The check finds the live entry whether or not the cited one exists.
	expectCataloged(mock, "warehouse", liveOrders).WillReturnRows(oneRow())
	expectCataloged(mock, "warehouse", liveOrders).WillReturnRows(oneRow())
	kept, err := store.FilterExistingRefTargets(context.Background(), cites(retiredOrders))
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Equal(t, retiredOrders, kept[0].EntityURN, "the caller's own reference is what it is told of")

	expectCataloged(mock, "warehouse", liveOrders).WillReturnRows(oneRow())
	mock.ExpectExec("INSERT INTO knowledge_page_entity_refs").
		WithArgs(sqlmock.AnyArg(), "p1", RefTargetCatalog, nil, nil, nil, nil, nil, nil, liveOrders, nil, RefSourcePromoted, "").
		WillReturnResult(sqlmock.NewResult(0, 1))
	refs := append(cites(retiredOrders), cites(liveOrders)...)
	require.NoError(t, store.AddEntityRefs(context.Background(), "p1", refs), "both names are one citation")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestACitationStaysWhereTheLiveTableLacksItsColumn(t *testing.T) {
	const column = "mcp:column:(trino,analytics,sales.public.orders,legacy)"
	withCopies(t, CatalogCopies{Live: func(context.Context, string) (string, error) {
		return "mcp:column:(trino,warehouse,sales.public.orders,legacy)", nil
	}})
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	mock.ExpectQuery("SELECT 1 FROM catalog_entities").WillReturnRows(sqlmock.NewRows([]string{"?column?"}))
	got, err := liveCitations(context.Background(), db, cites(column))
	require.NoError(t, err)
	assert.Equal(t, column, got[0].EntityURN)

	mock.ExpectQuery("SELECT 1 FROM catalog_entities").WillReturnError(errors.New("db down"))
	_, err = liveCitations(context.Background(), db, cites(column))
	require.ErrorContains(t, err, "db down")
}

func TestAFailedLiveLookupFailsTheWrite(t *testing.T) {
	withCopies(t, CatalogCopies{Live: func(context.Context, string) (string, error) { return "", errors.New("db down") }})
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := NewPostgresStore(db)
	ctx := context.Background()
	require.ErrorContains(t, store.ValidateRefTargets(ctx, cites(retiredOrders)), "db down")
	require.ErrorContains(t, store.AddEntityRefs(ctx, "p1", cites(retiredOrders)), "db down")
	require.ErrorContains(t, store.ReplaceEntityRefs(ctx, "p1", cites(retiredOrders)), "db down")
	require.NoError(t, mock.ExpectationsWereMet(), "nothing was written")
}

func TestReverseLookupIncludesRetiredCopies(t *testing.T) {
	withCopies(t, followingOrders())
	clause, args := reverseLookupFilter(cites(liveOrders)[0])
	assert.Contains(t, clause, "removed_at) IS NOT NULL", "another live entry keeps its own citations")
	assert.Equal(t, []any{liveOrders, pq.Array([]string{retiredOrders})}, args)
	clause, args = reverseLookupFilter(cites(retiredOrders)[0])
	assert.Equal(t, "r.entity_urn = $1", clause)
	assert.Equal(t, []any{retiredOrders}, args)
}
