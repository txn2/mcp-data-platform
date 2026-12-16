//go:build integration

package whimap

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRereadsRealDB (#3096): a source has one re-read at a time; a second is
// refused while the first waits or runs, a finished one is replaced by the
// next, a running one that went quiet is owed again, progress is written to
// the re-read it belongs to only, and the row goes with its source.
func TestRereadsRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('inbox', 'scratch')`)
	require.NoError(t, err)
	s := NewRereads(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	s.now = func() time.Time { return now }

	none, err := s.Get(ctx, "inbox")
	require.NoError(t, err)
	assert.Nil(t, none)

	first, err := s.Start(ctx, Reread{Source: "inbox", Folder: "INBOX", Since: "2026-12-01", StartedBy: "admin@example.com"})
	require.NoError(t, err)
	assert.Equal(t, RereadWaiting, first.State)
	assert.Equal(t, "2026-12-01", first.Since)
	_, err = s.Start(ctx, Reread{Source: "inbox", Folder: "Archive", Since: "2026-12-02"})
	require.ErrorIs(t, err, ErrRereadRunning, "a waiting re-read refuses another")

	owed, err := s.Owed(ctx)
	require.NoError(t, err)
	require.Len(t, owed, 1)

	first.State, first.Read, first.Counts = RereadRunning, 140, RereadCounts{Filed: 9, AlreadyFiled: 131}
	require.NoError(t, s.Record(ctx, first))
	owed, err = s.Owed(ctx)
	require.NoError(t, err)
	assert.Empty(t, owed, "a running re-read recording its progress is not owed")
	_, err = s.Start(ctx, Reread{Source: "inbox", Folder: "INBOX", Since: "2026-12-02"})
	require.ErrorIs(t, err, ErrRereadRunning, "a running re-read refuses another")

	s.now = func() time.Time { return now.Add(rereadStale + time.Minute) }
	owed, err = s.Owed(ctx)
	require.NoError(t, err)
	require.Len(t, owed, 1, "a running re-read that went quiet is owed again")
	assert.EqualValues(t, 140, owed[0].Read)

	s.now = func() time.Time { return now }
	finished := time.Now().UTC()
	first.State, first.FinishedAt = RereadFinished, &finished
	first.Counts.NotAllowed, first.Counts.Unauthenticated, first.Counts.Unreadable, first.Limited = 4, 2, 1, true
	require.NoError(t, s.Record(ctx, first))
	got, err := s.Get(ctx, "inbox")
	require.NoError(t, err)
	assert.Equal(t, RereadFinished, got.State)
	assert.Equal(t, RereadCounts{Filed: 9, AlreadyFiled: 131, NotAllowed: 4, Unauthenticated: 2, Unreadable: 1}, got.Counts)
	assert.True(t, got.Limited)
	require.NotNil(t, got.FinishedAt)

	s.now = func() time.Time { return now.Add(time.Hour) }
	second, err := s.Start(ctx, Reread{Source: "inbox", Folder: "Archive", Since: "2026-11-01", StartedBy: "other@example.com"})
	require.NoError(t, err, "a finished re-read is replaced by the next")
	assert.Equal(t, "Archive", second.Folder)
	assert.Zero(t, second.Read, "the next starts from nothing")
	assert.Nil(t, second.FinishedAt)

	first.Read = 9999
	require.NoError(t, s.Record(ctx, first), "progress of a replaced re-read")
	got, err = s.Get(ctx, "inbox")
	require.NoError(t, err)
	assert.Zero(t, got.Read, "never overwrites the re-read that replaced it")

	_, err = db.ExecContext(ctx, `DELETE FROM webhook_sources WHERE name = 'inbox'`)
	require.NoError(t, err)
	got, err = s.Get(ctx, "inbox")
	require.NoError(t, err)
	assert.Nil(t, got, "the re-read goes with its source")
}
