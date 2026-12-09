package sitecache

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// loadTimeout bounds one read of what is held.
	loadTimeout = 3 * time.Second
	// patience is how long a request waits for a read when what it held may
	// answer in its place.
	patience = time.Second
)

// errSlow is a read that did not answer in time.
var errSlow = errors.New("the read did not answer in time")

// Loaded is what a read found.
type Loaded[T any] struct {
	Value T
	// Size is what holding it costs in bytes.
	Size int64
	// Miss is a read that found nothing, held apart so that asking for what
	// does not exist never evicts what does.
	Miss bool
}

type heldEntry[T any] struct {
	value T
	gen   uint64
	at    time.Time
}

// Held is lookups held by key until something they read changes.
type Held[T any] struct {
	// Found and Misses hold the two kinds of answer; each may be shared
	// between Helds whose keys cannot meet.
	Found, Misses *LRU
	Changes       *Changes
	// TTL is how long an answer lasts with nothing known of changes.
	TTL time.Duration
	// Outage is how long an answer that may outlive the database does, from
	// when it was last known to hold.
	Outage time.Duration
	// Down is whether the last read failed, shared by the Helds that read one
	// database, so a request waits to learn of an outage once; nil is this
	// Held's own.
	Down *atomic.Bool
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	group singleflight.Group
	mu    sync.Mutex
	epoch uint64
	own   atomic.Bool
}

func (h *Held[T]) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Get is the value under key, read with load when none is held that answers.
// One read serves everyone waiting, whoever of them leaves. outlives says
// whether a value may answer while it cannot be read again; nil is never.
func (h *Held[T]) Get(ctx context.Context, key string, outlives func(T) bool, load func(context.Context) (Loaded[T], error)) (T, error) {
	held, state, mayStand := h.look(key, outlives)
	if state == Current {
		return held, nil
	}
	ch := h.read(ctx, key, load)
	if state == Stale || (mayStand && h.isDown()) {
		return held, nil
	}
	wait := loadTimeout
	if mayStand {
		wait = patience
	}
	v, err := await[T](ctx, ch, wait)
	if err != nil && mayStand {
		h.setDown(true)
		return held, nil
	}
	return v, err
}

// look is the value held under key, how far it can be relied on, and whether
// an expired one may answer while it cannot be read again.
func (h *Held[T]) look(key string, outlives func(T) bool) (value T, state State, mayStand bool) {
	e, ok := h.held(key)
	if !ok {
		return value, Expired, false
	}
	now := h.now()
	state, known := h.Changes.StateOf(e.gen, e.at, now, h.TTL)
	mayStand = state == Expired && outlives != nil && outlives(e.value) && now.Sub(known) < h.Outage
	return e.value, state, mayStand
}

func await[T any](ctx context.Context, ch <-chan singleflight.Result, wait time.Duration) (T, error) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	var zero T
	select {
	case r := <-ch:
		if r.Err != nil {
			return zero, r.Err
		}
		v, _ := r.Val.(T)
		return v, nil
	case <-timer.C:
		return zero, errSlow
	case <-ctx.Done():
		return zero, fmt.Errorf("waiting for a read: %w", ctx.Err())
	}
}

// read starts a read of key, or joins the one under way. A read begun before
// Clear is joined by nobody after it, and holds nothing.
func (h *Held[T]) read(ctx context.Context, key string, load func(context.Context) (Loaded[T], error)) <-chan singleflight.Result {
	h.mu.Lock()
	epoch := h.epoch
	h.mu.Unlock()
	shared := context.WithoutCancel(ctx)
	return h.group.DoChan(strconv.FormatUint(epoch, 10)+" "+key, func() (any, error) {
		// One that ended as this one was asked for may have just read it.
		if e, ok := h.held(key); ok {
			if state, _ := h.Changes.StateOf(e.gen, e.at, h.now(), h.TTL); state == Current {
				return e.value, nil
			}
		}
		rctx, cancel := context.WithTimeout(shared, loadTimeout)
		defer cancel()
		gen, at := h.Changes.Generation(), h.now()
		got, err := load(rctx)
		if err != nil {
			h.setDown(true)
			return nil, err
		}
		h.setDown(false)
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.epoch == epoch {
			h.hold(key, got, heldEntry[T]{value: got.Value, gen: gen, at: at})
		}
		return got.Value, nil
	})
}

func (h *Held[T]) hold(key string, got Loaded[T], e heldEntry[T]) {
	to, from := h.Found, h.Misses
	if got.Miss {
		to, from = from, to
	}
	from.Remove(key)
	to.Put(key, e, got.Size)
}

func (h *Held[T]) held(key string) (heldEntry[T], bool) {
	v, ok := h.Found.Get(key)
	if !ok {
		v, ok = h.Misses.Get(key)
	}
	if !ok {
		return heldEntry[T]{}, false
	}
	e, ok := v.(heldEntry[T])
	return e, ok
}

func (h *Held[T]) isDown() bool { return h.downFlag().Load() }

func (h *Held[T]) setDown(down bool) { h.downFlag().Store(down) }

func (h *Held[T]) downFlag() *atomic.Bool {
	if h.Down != nil {
		return h.Down
	}
	return &h.own
}

// Clear forgets everything held, and everything being read.
func (h *Held[T]) Clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.epoch++
	h.Found.Clear()
	h.Misses.Clear()
}
