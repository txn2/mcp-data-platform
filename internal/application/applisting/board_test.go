package applisting

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func counts(problems int) Counts {
	return Counts{Known: true, Problems: problems, Migrations: []PendingMigrations{}}
}

// A large application's counts are missing from the first list and in the
// next, and two lists in a row agree (#3583).
func TestOf_ASlowApplicationAppearsAfterOneRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reads atomic.Int32
		b := NewBoard(func(context.Context, string) (Counts, error) {
			reads.Add(1)
			time.Sleep(9 * time.Second)
			return counts(3), nil
		}, nil)
		began := time.Now()
		first := b.Of(t.Context(), []string{"large"}, 0)["large"]
		assert.Less(t, time.Since(began), time.Second)
		assert.Equal(t, Status{Counts: Unknown(), State: StateReading}, first)

		time.Sleep(10 * time.Second)
		second := b.Of(t.Context(), []string{"large"}, 0)["large"]
		third := b.Of(t.Context(), []string{"large"}, 0)["large"]
		assert.Equal(t, counts(3), second.Counts)
		assert.Equal(t, StateRead, second.State)
		require.NotNil(t, second.ReadAt)
		assert.Equal(t, began.UTC(), *second.ReadAt)
		assert.Equal(t, second, third)
		assert.EqualValues(t, 1, reads.Load(), "a page asked again at once starts no second read")

		// Later the list shows what it has while it reads again.
		time.Sleep(time.Minute)
		again := b.Of(t.Context(), []string{"large"}, 0)["large"]
		assert.Equal(t, counts(3), again.Counts)
		assert.Equal(t, StateReading, again.State)
		time.Sleep(10 * time.Second)
		assert.EqualValues(t, 2, reads.Load())
	})
}

// A list never shows a read that began before it was asked, so a change made
// just before is in it.
func TestOf_ReadsAfterItWasAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var now atomic.Int32
		b := NewBoard(func(context.Context, string) (Counts, error) {
			n := int(now.Load())
			time.Sleep(200 * time.Millisecond)
			return counts(n), nil
		}, nil)
		var early Status
		var wait sync.WaitGroup
		wait.Go(func() { early = b.Of(t.Context(), []string{"a"}, 0)["a"] })
		time.Sleep(100 * time.Millisecond)
		now.Store(1)
		late := b.Of(t.Context(), []string{"a"}, 0)["a"]
		wait.Wait()
		assert.Equal(t, 0, early.Problems)
		assert.Equal(t, 1, late.Problems)

		now.Store(2)
		assert.Equal(t, 1, b.Of(t.Context(), []string{"a"}, 5*time.Second)["a"].Problems, "young enough for this list")
	})
}

func TestOf_AStatusThatCannotBeReadSaysSo(t *testing.T) {
	b := NewBoard(func(context.Context, string) (Counts, error) { return counts(4), errors.New("down") }, nil)
	got := b.Of(t.Context(), []string{"a"}, 0)["a"]
	assert.Equal(t, StateFailed, got.State)
	assert.Equal(t, Unknown(), got.Counts)
	assert.NotNil(t, got.ReadAt)
}

// A read nothing answers ends, and what it found until then is not used.
func TestOf_AReadEndsAtItsLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := NewBoard(func(ctx context.Context, _ string) (Counts, error) {
			<-ctx.Done()
			return counts(9), nil
		}, nil)
		assert.Equal(t, StateReading, b.Of(t.Context(), []string{"a"}, 0)["a"].State)
		time.Sleep(readLimit + time.Second)
		got := b.Of(t.Context(), []string{"a"}, 0)["a"]
		assert.Equal(t, StateFailed, got.State)
		assert.False(t, got.Known)
	})
}

// A list whose reader went away keeps reading for the next one.
func TestOf_TheReadOutlivesTheRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := NewBoard(func(ctx context.Context, _ string) (Counts, error) {
			time.Sleep(2 * time.Second)
			return counts(1), ctx.Err()
		}, nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		b.Of(ctx, []string{"a"}, 0)
		time.Sleep(3 * time.Second)
		assert.Equal(t, counts(1), b.Of(t.Context(), []string{"a"}, 0)["a"].Counts)
	})
}

type brokenStore struct{ saved atomic.Int32 }

func (*brokenStore) Load(context.Context, []string) (map[string]Entry, error) {
	return nil, errors.New("down")
}

func (b *brokenStore) Save(context.Context, string, Entry) error {
	b.saved.Add(1)
	return errors.New("down")
}

func TestOf_WorksWithoutItsStore(t *testing.T) {
	st := &brokenStore{}
	b := NewBoard(func(context.Context, string) (Counts, error) { return counts(2), nil }, st)
	assert.Equal(t, counts(2), b.Of(t.Context(), []string{"a"}, 0)["a"].Counts)
	assert.EqualValues(t, 1, st.saved.Load())
}
