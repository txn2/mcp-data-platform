package audit

import (
	"context"
	"errors"
)

// ErrUnavailable is a store that was not taking writes: its database is
// restarting, failing over or out of reach. The same write may succeed a moment
// later, which no other error of a store says.
var ErrUnavailable = errors.New("the audit store is not available")

// BatchLogger is a Logger that records many events at once (#3700). After an
// error some of them may be recorded; recording the same events again records
// each once, which its id tells. An error that is ErrUnavailable is about the
// store, any other about the events.
type BatchLogger interface {
	Logger
	LogBatch(ctx context.Context, events []Event) error
}

// Follower is a BatchLogger that does work of its own after an event is
// recorded, such as cataloging the call. Log does both. Whoever calls LogBatch
// calls Follow for each event once the batch is recorded, so a batch that is
// tried again does that work once.
type Follower interface {
	Follow(ctx context.Context, event Event)
}

// LogBatch records events with l, one after another when it takes no batch. It
// is how a Logger that wraps another passes a batch on.
func LogBatch(ctx context.Context, l Logger, events []Event) error {
	if b, ok := l.(BatchLogger); ok {
		return b.LogBatch(ctx, events)
	}
	for _, e := range events {
		if err := l.Log(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

// Follow does what l does after an event LogBatch recorded.
func Follow(ctx context.Context, l Logger, event Event) {
	if _, ok := l.(BatchLogger); !ok {
		return // its Log did both
	}
	if f, ok := l.(Follower); ok {
		f.Follow(ctx, event)
	}
}
