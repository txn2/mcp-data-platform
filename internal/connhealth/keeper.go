package connhealth

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const (
	// keepEvery is how late a state may reach the database. A call never waits
	// for it, and one statement holds every connection called since.
	keepEvery   = 10 * time.Second
	keepTimeout = 5 * time.Second
)

// seen is what calls found since the last write.
type seen struct {
	last     connstate.Observation
	answered time.Time
}

// Keeper writes what calls find to the database, a few seconds later.
type Keeper struct {
	store Store

	mu    sync.Mutex
	found map[ID]seen
	stop  chan struct{}
	wg    sync.WaitGroup
}

// NewKeeper is a Keeper of store that has not begun.
func NewKeeper(store Store) *Keeper {
	return &Keeper{store: store, found: map[ID]seen{}, stop: make(chan struct{})}
}

// Note takes one observation. It is a connstate sink.
func (k *Keeper) Note(kind, connection string, o connstate.Observation) {
	k.mu.Lock()
	defer k.mu.Unlock()
	id := ID{kind, connection}
	s := k.found[id]
	s.last = o
	if o.State == connstate.Healthy {
		s.answered = o.At
	}
	k.found[id] = s
}

// Start begins writing.
func (k *Keeper) Start(ctx context.Context) {
	k.wg.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{
			Name: bgloop.NameConnectionStates, Every: keepEvery, Stop: k.stop, SpanPerUnit: true,
			Body:  k.flush,
			Final: func(ctx context.Context) { _ = k.flush(ctx) },
		})
	})
}

// Stop writes what is left and ends. It is called once.
func (k *Keeper) Stop() {
	close(k.stop)
	k.wg.Wait()
}

// flush writes what was found. What could not be written is tried again with
// the next, unless a call has found something newer.
func (k *Keeper) flush(ctx context.Context) error {
	k.mu.Lock()
	found := k.found
	k.found = map[ID]seen{}
	k.mu.Unlock()
	if len(found) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, keepTimeout)
	defer cancel()
	err := k.store.save(ctx, found)
	if err == nil {
		return nil
	}
	slog.WarnContext(ctx, "the states of connections were not kept; they are tried again", "error", logsan.SanitizeForLog(err.Error()))
	k.again(found)
	return err
}

// again takes back what could not be written, beside what calls found during
// the write.
func (k *Keeper) again(found map[ID]seen) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for id, newer := range k.found {
		if newer.answered.IsZero() {
			newer.answered = found[id].answered // it answered before it failed
		}
		found[id] = newer
	}
	k.found = found
}
