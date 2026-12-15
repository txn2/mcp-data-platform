package portalstore

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// TestApplyMarkFilterStarred: the starred filter reads the named person's own
// favorites, bound as an argument, and nothing narrows without it (#3073).
func TestApplyMarkFilterStarred(t *testing.T) {
	query, args := markWhere(t, portaldomain.AssetFilter{StarredBy: "user-a"})
	assert.Contains(t, query, "FROM portal_favorites fav WHERE fav.target_type = 'asset' AND fav.target_id = portal_assets.id AND fav.user_id = $1")
	assert.Equal(t, []any{"user-a"}, args)

	query, _ = markWhere(t, portaldomain.AssetFilter{})
	assert.NotContains(t, query, "portal_favorites")

	ranked, rargs, err := rankedCandidates(portaldomain.AssetFilter{StarredBy: "user-a", Verified: true})
	require.NoError(t, err)
	assert.Contains(t, ranked, "portal_favorites")
	assert.Contains(t, rargs, "user-a")
}

func TestStarredAmong(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store, ok := NewPostgresAssetStore(db, nil).(portaldomain.StarReader)
	require.True(t, ok, "the asset store reads stars")
	ctx := context.Background()
	q := regexp.QuoteMeta("SELECT target_id FROM portal_favorites WHERE user_id = $1 AND target_type = 'asset' AND target_id = ANY($2)")

	got, err := store.StarredAmong(ctx, "", []string{"a"})
	require.NoError(t, err)
	assert.Equal(t, []string{}, got, "no person names no stars, and reads nothing")
	got, err = store.StarredAmong(ctx, "user-a", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{}, got)

	mock.ExpectQuery(q).WithArgs("user-a", sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"target_id"}).AddRow("a").AddRow("c"))
	got, err = store.StarredAmong(ctx, "user-a", []string{"a", "b", "c"})
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "c"}, got)

	mock.ExpectQuery(q).WillReturnError(errors.New("boom"))
	_, err = store.StarredAmong(ctx, "user-a", []string{"a"})
	require.Error(t, err)

	mock.ExpectQuery(q).WillReturnRows(sqlmock.NewRows([]string{"target_id", "extra"}).AddRow("a", "x"))
	_, err = store.StarredAmong(ctx, "user-a", []string{"a"})
	require.Error(t, err, "a row that does not scan fails the read")

	mock.ExpectQuery(q).WillReturnRows(sqlmock.NewRows([]string{"target_id"}).AddRow("a").RowError(0, errors.New("cut")))
	_, err = store.StarredAmong(ctx, "user-a", []string{"a"})
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
