//go:build integration

package connoauth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// The database decides whether a sign-in still is the one that was read.
func TestReplaceWritesOverTheSameSignInAlone_RealDB(t *testing.T) {
	ctx, store, key := context.Background(), NewPostgresStore(testdb.New(t), nil), Key{Kind: KindMCP, Name: "chat"}
	for name, first := range map[string]PersistedToken{
		"signed in":             {Key: key, AccessToken: "a", RefreshToken: "r", AuthenticatedBy: "ana@example.com", AuthenticatedAt: time.Now(), Place: "home"},
		"of an earlier release": {Key: key, AccessToken: "a", RefreshToken: "r"},
	} {
		require.NoError(t, store.Set(ctx, first), name)
		read, err := store.Get(ctx, key)
		require.NoError(t, err)
		next := *read
		next.AccessToken, next.Place = "b", "home, renewed"
		kept, err := store.Replace(ctx, *read, &next)
		require.NoError(t, err)
		assert.True(t, kept, name)
		now, err := store.Get(ctx, key)
		require.NoError(t, err)
		assert.Equal(t, "b", now.AccessToken)
		assert.Equal(t, "home, renewed", now.Place)

		kept, err = store.Replace(ctx, *read, &next)
		require.NoError(t, err)
		assert.False(t, kept, "%s: its place is another one by now", name)
		ended, err := store.Replace(ctx, *read, nil)
		require.NoError(t, err)
		assert.False(t, ended, name)
		listed, err := store.List(ctx)
		require.NoError(t, err)
		require.Len(t, listed, 1)
		ended, err = store.Replace(ctx, listed[0], nil)
		require.NoError(t, err)
		assert.True(t, ended, "%s: a listed row is enough to end it", name)
		kept, err = store.Replace(ctx, *now, &next)
		require.NoError(t, err)
		assert.False(t, kept, "%s: one that ended does not come back", name)
		_, err = store.Get(ctx, key)
		require.ErrorIs(t, err, ErrTokenNotFound)
	}
}
