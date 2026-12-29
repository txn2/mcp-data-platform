package audit

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/observability"
)

const (
	// maxBatch is the most events one store write carries. A row holds at most
	// DefaultMaxParametersChars of arguments, so a batch stays a few megabytes
	// at its largest.
	maxBatch = 200

	// DefaultAsyncRetryFor is how long the writer tries again while the store
	// is not available: longer than a database takes to restart or fail over.
	DefaultAsyncRetryFor = time.Minute

	firstRetryWait = 100 * time.Millisecond
	maxRetryWait   = 2 * time.Second
)

// batchWrite is one batch on its way to the store.
type batchWrite struct {
	w      *AsyncWriter
	stored []Event
	// until ends the tries, once the store did not answer; zero while it does.
	until time.Time
	// gaveUp is the reason the rest of the batch is lost for, and err what the
	// store said last.
	gaveUp string
	err    error
}

// writeBatch stores events, then does the work that follows each. It reports
// whether the store took any.
func (w *AsyncWriter) writeBatch(events []Event) bool {
	b := &batchWrite{w: w}
	b.store(events)
	w.follow(b.stored)
	return len(b.stored) > 0
}

// store writes events, in halves when the store refuses them or does not finish
// in time, so an event it cannot take is lost alone. While the store is not
// available it tries again until the writer's retry time is over.
func (b *batchWrite) store(events []Event) {
	for wait := firstRetryWait; ; wait = min(wait*2, maxRetryWait) {
		if b.gaveUp != "" {
			b.w.losses.add(events, b.gaveUp, b.err)
			return
		}
		reason, err := b.w.attempt(events)
		if reason == "" {
			b.stored = append(b.stored, events...)
			b.until = time.Time{}
			b.w.progressed()
			return
		}
		if !b.again(events, reason, err, wait) {
			return
		}
	}
}

// again deals with a write that failed, and reports whether the same events are
// to be tried again, after wait or as the ones it gave up on.
func (b *batchWrite) again(events []Event, reason string, err error, wait time.Duration) bool {
	refused := reason == observability.AuditDropWriteFailed && !errors.Is(err, ErrUnavailable)
	switch {
	case refused && len(events) == 1:
		b.w.losses.add(events, reason, err)
		return false
	case !refused && b.over(wait):
		b.gaveUp, b.err = reason, err
		return true
	case refused, reason == observability.AuditDropTimeout && len(events) > 1:
		half := len(events) / 2
		b.store(events[:half])
		b.store(events[half:])
		return false
	}
	b.w.pause(wait)
	return true
}

// over reports whether another try after wait would be too late.
func (b *batchWrite) over(wait time.Duration) bool {
	if b.until.IsZero() {
		b.until = time.Now().Add(b.w.retryFor)
	}
	return b.w.baseCtx.Err() != nil || time.Now().Add(wait).After(b.until)
}

// attempt is one store write. The reason is empty when it succeeded.
func (w *AsyncWriter) attempt(events []Event) (reason string, err error) {
	ctx, cancel := context.WithTimeout(w.baseCtx, w.writeTimeout)
	defer cancel()
	start := time.Now()
	err = w.batch.LogBatch(ctx, events)
	reason = writeLossReason(ctx, err)
	w.metrics.RecordAuditWrite(ctx, writeResult(reason), time.Since(start))
	return reason, err
}

// pause waits d, or until Close abandons the backlog.
func (w *AsyncWriter) pause(d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-w.baseCtx.Done():
	}
}

// follow does the work that follows each stored event, each within the write
// timeout. When one runs out of time the rest is left: a database that hangs
// would hold the writer for that long per event.
func (w *AsyncWriter) follow(stored []Event) {
	for i, e := range stored {
		ctx, cancel := context.WithTimeout(w.baseCtx, w.writeTimeout)
		Follow(ctx, w.batch, e)
		late := ctx.Err() != nil
		cancel()
		if late {
			slog.Warn("audit: the work that follows recorded calls ran out of time", "calls", len(stored)-i)
			return
		}
		w.progressed()
	}
}
