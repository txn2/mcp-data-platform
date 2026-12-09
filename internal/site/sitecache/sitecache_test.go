package sitecache

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLRU_EvictsOneAtATimeByBytes(t *testing.T) {
	c := NewLRU(3 * (entryOverhead + 11))
	for _, k := range []string{"a", "b", "c"} {
		c.Put(k, k, 10)
	}
	_, ok := c.Get("a")
	require.True(t, ok)
	c.Put("d", "d", 10)
	assert.Equal(t, 3, c.Len())
	_, ok = c.Get("b")
	assert.False(t, ok, "the least recently read goes")
	c.Put("d", "longer", 1<<20)
	_, ok = c.Get("d")
	assert.False(t, ok, "a value over the limit is not held, nor what it replaced")
	assert.Equal(t, 2, c.Len())
	c.Remove("a")
	c.Remove("nothing")
	assert.Equal(t, int64(entryOverhead+11), c.Used())
	c.Clear()
	assert.Zero(t, c.Used())
}

func TestChanges_States(t *testing.T) {
	t0 := time.Unix(1000, 0)
	at := t0.Add
	state := func(c *Changes, gen uint64, now time.Time) State {
		s, _ := c.StateOf(gen, t0, now, 500*time.Millisecond)
		return s
	}
	var none *Changes
	assert.Equal(t, Current, state(none, 0, at(time.Millisecond)))
	assert.Equal(t, Expired, state(none, 0, at(time.Second)))
	assert.Zero(t, none.Generation())

	now := t0
	c := &Changes{Now: func() time.Time { return now }}
	assert.Equal(t, Expired, state(c, 0, at(time.Second)), "unconfirmed, it lasts its time to live")
	c.Confirm(at(time.Hour))
	c.Confirm(at(time.Minute))
	assert.Equal(t, Current, state(c, 0, at(time.Hour+time.Second)))
	_, known := c.StateOf(0, t0, at(2*time.Hour), time.Second)
	assert.Equal(t, at(time.Hour), known)
	assert.Equal(t, Expired, state(c, 0, at(time.Hour+confirmFor)))

	now = at(time.Hour)
	c.Changed()
	assert.Equal(t, Stale, state(c, 0, at(time.Hour+time.Millisecond)))
	assert.Equal(t, Expired, state(c, 0, at(time.Hour+grace)))
	c.Changed()
	assert.Equal(t, Expired, state(c, 0, at(time.Hour+time.Millisecond)), "two changes behind is never relied on")
}

func newHeld() *Held[string] {
	return &Held[string]{Found: NewLRU(1 << 20), Misses: NewLRU(1 << 20), TTL: time.Minute, Outage: time.Hour}
}

func TestHeld_OneReadServesEveryoneWaiting(t *testing.T) {
	h := newHeld()
	var reads atomic.Int64
	release := make(chan struct{})
	load := func(context.Context) (Loaded[string], error) { //nolint:unparam // the shape of a read
		reads.Add(1)
		<-release
		return Loaded[string]{Value: "v"}, nil
	}
	got := make(chan string, 20)
	for range 20 {
		go func() {
			v, _ := h.Get(context.Background(), "k", nil, load)
			got <- v
		}()
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := h.Get(gone, "k", nil, load)
	require.ErrorIs(t, err, context.Canceled, "someone who leaves does not fail the rest")
	close(release)
	for range 20 {
		assert.Equal(t, "v", <-got)
	}
	_, err = h.Get(context.Background(), "k", nil, load)
	require.NoError(t, err)
	assert.Equal(t, int64(1), reads.Load())
}

func TestHeld_AReadBegunBeforeAClearHoldsNothing(t *testing.T) {
	h := newHeld()
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = h.Get(context.Background(), "k", nil, func(context.Context) (Loaded[string], error) {
			close(started)
			<-release
			return Loaded[string]{Value: "before"}, nil
		})
	}()
	<-started
	h.Clear()
	v, err := h.Get(context.Background(), "k", nil, func(context.Context) (Loaded[string], error) { return Loaded[string]{Value: "after"}, nil })
	require.NoError(t, err)
	assert.Equal(t, "after", v)
	close(release)
	<-done
	v, _ = h.Get(context.Background(), "k", nil, func(context.Context) (Loaded[string], error) { return Loaded[string]{}, errors.New("not read") })
	assert.Equal(t, "after", v)
}

func TestHeld_MissesAreHeldApart(t *testing.T) {
	h := newHeld()
	for i := range 10 {
		_, err := h.Get(context.Background(), strconv.Itoa(i), nil, func(context.Context) (Loaded[string], error) { return Loaded[string]{Miss: true}, nil })
		require.NoError(t, err)
	}
	assert.Equal(t, 10, h.Misses.Len())
	assert.Zero(t, h.Found.Len())
	h.Now = func() time.Time { return time.Now().Add(time.Hour) }
	v, err := h.Get(context.Background(), "1", nil, func(context.Context) (Loaded[string], error) { return Loaded[string]{Value: "made"}, nil })
	require.NoError(t, err)
	assert.Equal(t, "made", v)
	assert.Equal(t, 9, h.Misses.Len(), "a miss that is found is no longer a miss")
}

func TestHeld_WhatMayOutliveAFailureDoes(t *testing.T) {
	h := newHeld()
	ok := func(context.Context) (Loaded[string], error) { return Loaded[string]{Value: "v"}, nil }
	down := func(context.Context) (Loaded[string], error) { return Loaded[string]{}, errors.New("down") }
	always := func(string) bool { return true }
	_, err := h.Get(context.Background(), "k", always, ok)
	require.NoError(t, err)
	h.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	for range 2 {
		v, err := h.Get(context.Background(), "k", always, down)
		require.NoError(t, err)
		assert.Equal(t, "v", v)
	}
	_, err = h.Get(context.Background(), "k", nil, down)
	require.Error(t, err)
	h.Now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	_, err = h.Get(context.Background(), "k", always, down)
	require.Error(t, err, "past the outage limit")
}
