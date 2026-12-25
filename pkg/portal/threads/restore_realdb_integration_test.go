//go:build integration

package threads

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func say(id, thread, who string) ThreadEvent {
	return ThreadEvent{ID: id, ThreadID: thread, EventType: EventTypeComment, AuthorID: who, AuthorEmail: who + "@example.com", Body: "words of " + id}
}

// TestAnsweredRealDB: a reply by somebody else answers an open thread, except
// one that must be closed, and taking that reply away opens it again (#3307).
func TestAnsweredRealDB(t *testing.T) {
	ctx := context.Background()
	s := &postgresThreadStore{db: testdb.New(t)}
	open := func(id string, must bool) {
		_, err := s.CreateThread(ctx, Thread{
			ID: id, Kind: ThreadKindQuestion, TargetType: targetTypeStandalone, AuthorID: "lena", AuthorEmail: "lena@example.com", RequiresResolution: must,
		}, say(id+"-1", id, "lena"))
		require.NoError(t, err)
	}
	status := func(id string) string {
		got, err := s.GetThread(ctx, id)
		require.NoError(t, err)
		return got.Status
	}
	reply := func(id, thread, who string) {
		_, err := s.AppendEvent(ctx, say(id, thread, who))
		require.NoError(t, err)
	}
	open("a", false)
	reply("a-2", "a", "lena")
	assert.Equal(t, ThreadStatusOpen, status("a"), "its author adding to it answers nothing")
	reply("a-3", "a", "alex")
	assert.Equal(t, ThreadStatusAnswered, status("a"))
	_, err := s.DeleteEvent(ctx, "a", "a-3", "alex@example.com")
	require.NoError(t, err)
	assert.Equal(t, ThreadStatusOpen, status("a"), "the answer is gone")
	require.NoError(t, s.RestoreEvent(ctx, "a", "a-3", "Alex@example.com"))
	assert.Equal(t, ThreadStatusAnswered, status("a"))

	open("m", true)
	reply("m-2", "m", "alex")
	assert.Equal(t, ThreadStatusOpen, status("m"), "somebody must close it")

	open("c", false)
	answered := ThreadStatusAnswered
	require.NoError(t, s.UpdateThread(ctx, "c", ThreadUpdate{Status: &answered}, "alex", "alex@example.com"))
	reply("c-2", "c", "alex")
	_, err = s.DeleteEvent(ctx, "c", "c-2", "alex@example.com")
	require.NoError(t, err)
	assert.Equal(t, ThreadStatusAnswered, status("c"), "a status somebody chose stays")
}

// TestRestoreRealDB: what was deleted comes back, once, for who deleted it.
func TestRestoreRealDB(t *testing.T) {
	ctx := context.Background()
	s := &postgresThreadStore{db: testdb.New(t)}
	for _, id := range []string{"lone", "whole"} {
		_, err := s.CreateThread(ctx, Thread{ID: id, Kind: ThreadKindComment, TargetType: targetTypeStandalone, AuthorID: "lena", AuthorEmail: "lena@example.com"}, say(id+"-1", id, "lena"))
		require.NoError(t, err)
	}
	there := func(id string) bool {
		got, err := s.GetThread(ctx, id)
		return err == nil && got != nil && got.DeletedAt == nil
	}
	gone, err := s.DeleteEvent(ctx, "lone", "lone-1", "lena@example.com")
	require.NoError(t, err)
	require.True(t, gone)
	require.ErrorIs(t, s.RestoreEvent(ctx, "lone", "lone-1", "alex@example.com"), ErrRestoreChanged, "somebody else deleted it")
	assert.False(t, there("lone"))
	require.NoError(t, s.RestoreEvent(ctx, "lone", "lone-1", "lena@example.com"))
	assert.True(t, there("lone"), "the thread went with its message, and comes back with it")
	e, err := s.GetEvent(ctx, "lone", "lone-1")
	require.NoError(t, err)
	assert.Equal(t, "words of lone-1", e.Body)
	require.ErrorIs(t, s.RestoreEvent(ctx, "lone", "lone-1", "lena@example.com"), ErrRestoreChanged)

	_, err = s.AppendEvent(ctx, say("whole-2", "whole", "alex"))
	require.NoError(t, err)
	_, err = s.DeleteEvent(ctx, "whole", "whole-2", "alex@example.com")
	require.NoError(t, err)
	require.NoError(t, s.SoftDeleteThread(ctx, "whole"))
	require.ErrorIs(t, s.RestoreEvent(ctx, "whole", "whole-2", "alex@example.com"), ErrRestoreChanged, "the thread was deleted since")
	assert.False(t, there("whole"))
	require.NoError(t, s.RestoreThread(ctx, "whole"))
	assert.True(t, there("whole"))
	require.ErrorIs(t, s.RestoreThread(ctx, "whole"), ErrRestoreChanged)
}

// TestReadUpToRealDB: a change by somebody who has not read what another person
// wrote since is refused with what that was, and writes nothing (#3306).
func TestReadUpToRealDB(t *testing.T) {
	ctx := context.Background()
	s := &postgresThreadStore{db: testdb.New(t)}
	for _, id := range []string{"a", "b"} {
		_, err := s.CreateThread(ctx, Thread{ID: id, Kind: ThreadKindQuestion, TargetType: targetTypeStandalone, AuthorID: "lena", AuthorEmail: "lena@example.com"}, say(id+"-1", id, "lena"))
		require.NoError(t, err)
	}
	write := func(r Reader, id string) error {
		_, err := s.ReadUpTo(r).AppendEvent(ctx, say(id, "a", "lena"))
		return err
	}
	_, err := s.AppendEvent(ctx, say("a-2", "a", "alex"))
	require.NoError(t, err)
	_, err = s.AppendEvent(ctx, say("a-3", "a", "lena"))
	require.NoError(t, err)

	var o *OvertakenError
	require.ErrorAs(t, write(Reader{After: "a-1", ID: "lena"}, "a-4"), &o)
	assert.Equal(t, []string{"a-2", "a-3", ThreadStatusAnswered}, []string{o.Last.ID, o.Newest, o.Status}, "what somebody else wrote, though their own came later")
	require.ErrorAs(t, write(Reader{After: "a-1", Email: "LENA@example.com"}, "a-4"), &o, "a person is known by their address too")
	assert.Equal(t, "a-2", o.Last.ID)

	_, err = s.DeleteEvent(ctx, "a", "a-2", "alex@example.com")
	require.NoError(t, err)
	require.NoError(t, write(Reader{After: "a-1", ID: "lena"}, "a-4"), "what was deleted since is in nobody's way")

	by, err := EventsOf(ctx, s.db, []string{"a", "b", "none"})
	require.NoError(t, err)
	require.Len(t, by, 2)
	alone, err := s.ListEvents(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, alone, by["a"])
	assert.Len(t, by["b"], 1)
}
