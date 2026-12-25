package applisting

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const (
	// Grace is how long a list waits for the counts it asked for.
	Grace = 600 * time.Millisecond
	// readLimit ends a read nothing answers, which then counts as failed.
	readLimit = 2 * time.Minute
	// slowAge is how long the counts of an application a list cannot wait for
	// are shown before they are read again: a page that is asked for every
	// second must not keep such a read going without a pause.
	slowAge = 20 * time.Second
	// atOnce is how many applications are read together: each takes several
	// connections, and all of them must leave some for everyone else.
	atOnce = 4
)

// Entry is an application's counts and when they were read.
type Entry struct {
	Counts Counts
	ReadAt time.Time
	Took   time.Duration
}

// Store keeps the last entry of every application.
type Store interface {
	Load(ctx context.Context, ids []string) (map[string]Entry, error)
	Save(ctx context.Context, id string, e Entry) error
}

// Board keeps every application's status as counts, so that a list of
// applications answers at once whatever their size (#3583). Reading one status
// takes as long as the application is large and its database is slow; a list
// waits for it a moment, and shows what was read last when it is not done by
// then. The read goes on without the list and is kept for the next one.
type Board struct {
	// Read reads one application's status.
	Read func(ctx context.Context, id string) (Counts, error)
	// Store keeps what was read; nil keeps it in memory.
	Store Store

	mu    sync.Mutex
	runs  map[string]*run
	held  map[string]Entry
	slots chan struct{}
}

// NewBoard is a board that reads with read and keeps the result in store.
func NewBoard(read func(ctx context.Context, id string) (Counts, error), store Store) *Board {
	return &Board{Read: read, Store: store, runs: map[string]*run{}, held: map[string]Entry{}, slots: make(chan struct{}, atOnce)}
}

// run is one read of one application, which every list that asked before it
// began waits for.
type run struct {
	began bool
	next  *run
	done  chan struct{}
	entry Entry
}

// Of is the counts of the named applications, none older than maxAge unless
// reading them takes longer than Grace.
func (b *Board) Of(ctx context.Context, ids []string, maxAge time.Duration) map[string]Status {
	kept := b.load(ctx, ids)
	asked := map[string]*run{}
	for _, id := range ids {
		if e, ok := kept[id]; !ok || stale(e, maxAge) {
			asked[id] = b.ask(ctx, id)
		}
	}
	patience := time.NewTimer(Grace)
	defer patience.Stop()
	waiting := true
	out := make(map[string]Status, len(ids))
	for _, id := range ids {
		r := asked[id]
		if r != nil && waiting {
			select {
			case <-r.done:
			case <-patience.C:
				waiting = false
			case <-ctx.Done():
				waiting = false
			}
		}
		out[id] = answer(r, kept, id)
	}
	return out
}

// stale reports whether e has to be read again for a list that wants nothing
// older than maxAge.
func stale(e Entry, maxAge time.Duration) bool {
	age := time.Since(e.ReadAt)
	if e.Took >= Grace {
		return age > slowAge+e.Took
	}
	return age >= maxAge
}

// answer is what a list shows: the read it waited for, else what was kept.
func answer(r *run, kept map[string]Entry, id string) Status {
	if r != nil {
		select {
		case <-r.done:
			return shown(r.entry, StateRead)
		default:
		}
	}
	e, ok := kept[id]
	switch {
	case !ok:
		return Status{Counts: Unknown(), State: StateReading}
	case r != nil:
		return shown(e, StateReading)
	}
	return shown(e, StateRead)
}

// shown is an entry as a list shows it. A status that could not be read says
// so, whether or not it is being read again.
func shown(e Entry, state string) Status {
	if !e.Counts.Known && state == StateRead {
		state = StateFailed
	}
	at := e.ReadAt.UTC()
	return Status{Counts: e.Counts, State: state, ReadAt: &at}
}

// ask joins a read of id that has not begun, or starts the next one: a read
// that began before the caller asked may miss what the caller just changed.
func (b *Board) ask(ctx context.Context, id string) *run {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur := b.runs[id]
	if cur == nil {
		cur = &run{done: make(chan struct{})}
		b.runs[id] = cur
		go b.drive(context.WithoutCancel(ctx), id, cur)
		return cur
	}
	if !cur.began {
		return cur
	}
	if cur.next == nil {
		cur.next = &run{done: make(chan struct{})}
	}
	return cur.next
}

// drive reads id until nobody asks for a later read.
func (b *Board) drive(ctx context.Context, id string, r *run) {
	for r != nil {
		b.slots <- struct{}{}
		b.mu.Lock()
		r.began = true
		b.mu.Unlock()
		r.entry = b.read(ctx, id)
		<-b.slots
		b.keep(ctx, id, r.entry)
		close(r.done)
		b.mu.Lock()
		if r = r.next; r == nil {
			delete(b.runs, id)
		} else {
			b.runs[id] = r
		}
		b.mu.Unlock()
	}
}

// read reads one application. What a read ended by its limit found is not
// used: a part it could not reach would be counted as a problem.
func (b *Board) read(ctx context.Context, id string) Entry {
	ctx, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	began := time.Now()
	counts, err := b.Read(ctx, id)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		slog.WarnContext(ctx, "application: reading the counts for the list failed",
			"application", logsan.SanitizeForLog(id), "error", logsan.SanitizeForLog(err.Error()))
		counts = Unknown()
	}
	return Entry{Counts: counts, ReadAt: began, Took: time.Since(began)}
}

func (b *Board) load(ctx context.Context, ids []string) map[string]Entry {
	if b.Store != nil {
		kept, err := b.Store.Load(ctx, ids)
		if err == nil {
			return kept
		}
		slog.WarnContext(ctx, "application: loading the kept counts failed", "error", logsan.SanitizeForLog(err.Error()))
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]Entry{}
	for _, id := range ids {
		if e, ok := b.held[id]; ok {
			out[id] = e
		}
	}
	return out
}

func (b *Board) keep(ctx context.Context, id string, e Entry) {
	if b.Store == nil {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.held[id] = e
		return
	}
	if err := b.Store.Save(ctx, id, e); err != nil {
		slog.WarnContext(ctx, "application: keeping the counts failed",
			"application", logsan.SanitizeForLog(id), "error", logsan.SanitizeForLog(err.Error()))
	}
}
