//go:build integration

package notifyprefs

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestPrefsStoreRealDB round-trips per-category preferences against the real
// schema (#2906): a category named in an update changes, the others keep
// their value, and a read returns every category.
func TestPrefsStoreRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()

	p, err := store.Get(ctx, "new@example.com")
	require.NoError(t, err)
	require.Equal(t, notification.ModeImmediate, p.ModeFor(notification.CategoryComment))

	p, err = store.Set(ctx, "new@example.com", notification.PrefsUpdate{Categories: map[string]string{
		notification.CategoryComment: notification.ModeOff,
		notification.CategoryShare:   notification.ModeDaily,
	}})
	require.NoError(t, err)
	require.Equal(t, notification.ModeOff, p.ModeFor(notification.CategoryComment))

	_, err = store.Set(ctx, "new@example.com", notification.PrefsUpdate{Categories: map[string]string{
		notification.CategoryAlert: notification.ModeOff,
	}})
	require.NoError(t, err)

	p, err = store.Get(ctx, "new@example.com")
	require.NoError(t, err)
	require.Equal(t, notification.ModeOff, p.ModeFor(notification.CategoryComment))
	require.Equal(t, notification.ModeDaily, p.ModeFor(notification.CategoryShare))
	require.Equal(t, notification.ModeOff, p.ModeFor(notification.CategoryAlert))
	require.Equal(t, notification.ModeImmediate, p.ModeFor(notification.CategoryMention))
	require.Len(t, p.Categories, len(notification.EmailCategories))
}
