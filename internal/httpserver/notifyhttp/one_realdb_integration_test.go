//go:build integration

package notifyhttp

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// TestOneAndSince_RealDB (#3601): a notification is read as the Inbox shows it, for
// its own reader alone, not before its time and not without the area it belongs to.
func TestOneAndSince_RealDB(t *testing.T) {
	f := newListFixture(t)
	with := func(feedback bool) context.Context {
		return portalperm.WithAccess(context.Background(), persona.PortalAccess{Feedback: &feedback})
	}
	share, mention, channel, later, bens := f.ids[0], f.ids[1], f.ids[2], f.ids[3], f.ids[4]
	const ann = "ann@example.com"
	one, err := One(with(true), f.db, ann, mention)
	require.NoError(t, err)
	require.NotNil(t, one)
	assert.Equal(t, "ann@example.com", one.Recipient, "whoever judges it asks whose it is")
	assert.Equal(t, "mention", one.Category)
	assert.Equal(t, "is a gift card a sale?", one.Payload.Message)
	assert.Equal(t, "th-1", one.ThreadID)
	assert.True(t, one.Unread)
	for what, get := range map[string]func() (*Shown, error){
		"not shown yet":         func() (*Shown, error) { return One(with(true), f.db, ann, later) },
		"somebody else's":       func() (*Shown, error) { return One(with(true), f.db, ann, bens) },
		"without Feedback":      func() (*Shown, error) { return One(with(false), f.db, ann, mention) },
		"one that is not there": func() (*Shown, error) { return One(with(true), f.db, ann, 99_999_999) },
	} {
		got, err := get()
		require.NoError(t, err, what)
		assert.Nil(t, got, what)
	}

	since := func(ctx context.Context, away time.Duration, most int) []int64 {
		t.Helper()
		ids, err := Since(ctx, f.db, ann, away, most)
		require.NoError(t, err)
		return ids
	}
	assert.Equal(t, []int64{share, mention, channel}, since(with(true), time.Hour, 50))
	assert.Equal(t, []int64{share}, since(with(true), 330*time.Second, 50), "only what came since")
	assert.Equal(t, []int64{share, channel}, since(with(false), time.Hour, 50))
	assert.Equal(t, []int64{share}, since(with(true), time.Hour, 1), "the newest")
	_, err = f.db.Exec(`UPDATE notifications SET read_at = NOW() WHERE id = $1`, share)
	require.NoError(t, err)
	assert.Equal(t, []int64{mention, channel}, since(with(true), time.Hour, 50), "not what they read")
	one, err = One(with(true), f.db, ann, share)
	require.NoError(t, err)
	assert.False(t, one.Unread)
}
