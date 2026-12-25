//go:build integration

package notifyprefs

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestChoiceRealDB changes the choices of an address without a row and of one
// that chose in the settings, and reads back what it was before (#3533).
func TestChoiceRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()

	c, err := store.Choice(ctx, "guest@example.com")
	require.NoError(t, err)
	require.Len(t, c.Modes, len(notification.EmailCategories))
	require.Empty(t, c.Before)

	stop := func(c *Choice) {
		c.Before[notification.CategoryShare] = c.Modes[notification.CategoryShare]
		c.Modes[notification.CategoryShare] = notification.ModeOff
	}
	require.NoError(t, store.Choose(ctx, "guest@example.com", stop))
	c, err = store.Choice(ctx, "guest@example.com")
	require.NoError(t, err)
	require.Equal(t, notification.ModeOff, c.Modes[notification.CategoryShare])
	require.Equal(t, map[string]string{notification.CategoryShare: notification.ModeImmediate}, c.Before)

	_, err = store.Set(ctx, "member@example.com", notification.PrefsUpdate{Categories: map[string]string{notification.CategoryShare: notification.ModeDaily}})
	require.NoError(t, err)
	require.NoError(t, store.Choose(ctx, "member@example.com", stop))
	p, err := store.Get(ctx, "member@example.com")
	require.NoError(t, err)
	require.Equal(t, notification.ModeOff, p.ModeFor(notification.CategoryShare), "the send path reads the same choice")
	c, err = store.Choice(ctx, "member@example.com")
	require.NoError(t, err)
	require.Equal(t, notification.ModeDaily, c.Before[notification.CategoryShare])
}
