package audit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/observability"
)

const (
	// DefaultAsyncQueueCapacity is the bounded-queue depth used when no
	// capacity option is supplied. Sized so a brief store stall (a slow
	// transaction, a failover) buffers rather than drops, while a
	// sustained outage sheds load instead of growing without bound.
	DefaultAsyncQueueCapacity = 1024

	// DefaultAsyncWriteTimeout bounds a single store write. The store must
	// honor context cancellation (the PostgreSQL store's ExecContext
	// does); a write that exceeds this deadline is abandoned.
	DefaultAsyncWriteTimeout = 5 * time.Second

	// DefaultAsyncMaxWait is the longest one Log call waits for room in a full
	// queue before its event is dropped.
	DefaultAsyncMaxWait = 5 * time.Second

	// DefaultAsyncStallAfter is how long the store may record nothing before a
	// full queue is taken for a stalled store. From then on no Log call waits,
	// however many there are, until the store records again.
	DefaultAsyncStallAfter = 2 * time.Second
)

// AsyncWriter decouples audit emission from storage latency. Events are queued
// on a bounded channel and written by a single goroutine, many at a time when
// the logger is a BatchLogger (#3700).
//
// When the queue is full, Log waits for room for as long as the store keeps
// recording, and at most DefaultAsyncMaxWait, so a burst slows its callers down
// and loses nothing. A stalled store ends the waiting for every caller at once;
// events are then dropped and counted, because delivery is best-effort.
//
// The single-goroutine design is the bound: no matter how many concurrent tool
// calls enqueue or how long the store stalls, exactly one write goroutine
// exists, so a stalled database can never accumulate goroutines. Compare the
// old per-call detached goroutine, which grew without limit under a stalled
// store (issue #884).
type AsyncWriter struct {
	logger       Logger
	batch        BatchLogger // logger, when it takes batches
	queue        chan queued
	writeTimeout time.Duration
	retryFor     time.Duration
	maxWait      time.Duration
	stallAfter   time.Duration
	metrics      *observability.Metrics

	// began is when the writer was made, and progress how long after it the
	// store last recorded an event of the batch it has now, or was given that
	// batch. It is resting while the store has none.
	began    time.Time
	progress atomic.Int64

	// mu guards closed and serializes the queue close against concurrent
	// enqueues. Log takes it for reading and holds it across the send so
	// Close (write lock) cannot close the channel mid-send; this is what
	// makes close(queue) safe without a send-on-closed-channel panic.
	// closing ends the waits of the calls that hold it.
	mu        sync.RWMutex
	closed    bool
	closing   chan struct{}
	closeOnce sync.Once

	// baseCtx is the parent of every per-write timeout context. Close
	// cancels it once its own deadline passes, so any write in flight (or
	// still queued) is abandoned immediately rather than executing against
	// a store the platform is about to tear down (issue #884). A store
	// that honors cancellation therefore returns fast; the drain goroutine
	// then burns through the backlog and exits instead of writing into a
	// closed connection pool.
	baseCtx    context.Context
	baseCancel context.CancelFunc

	losses losses
	done   chan struct{}
}

// resting is AsyncWriter.progress while the store is owed nothing, so a burst
// that fills the queue before the writer wakes is not taken for a stall.
const resting = -1

// queued is one item on the writer's queue: either an event to store or a
// flush barrier. The barrier travels the same channel as the events so the
// single drain goroutine reaching it proves every event enqueued before it has
// already been written — see Flush.
type queued struct {
	event   Event
	barrier chan struct{}
}

// AsyncOption configures an AsyncWriter.
type AsyncOption func(*AsyncWriter)

// WithQueueCapacity sets the bounded queue depth. Non-positive values are
// ignored so the default capacity stands.
func WithQueueCapacity(n int) AsyncOption {
	return func(w *AsyncWriter) {
		if n > 0 {
			w.queue = make(chan queued, n)
		}
	}
}

// WithWriteTimeout sets the per-write timeout. Non-positive values are ignored
// so the default timeout stands.
func WithWriteTimeout(d time.Duration) AsyncOption {
	return func(w *AsyncWriter) {
		if d > 0 {
			w.writeTimeout = d
		}
	}
}

// WithRetryFor sets how long a batch is tried again while the store is not
// available. Non-positive values are ignored so the default stands.
func WithRetryFor(d time.Duration) AsyncOption {
	return func(w *AsyncWriter) {
		if d > 0 {
			w.retryFor = d
		}
	}
}

// WithBackpressure sets how long one Log call waits for room in a full queue,
// and how long the store may record nothing before no call waits. Non-positive
// values are ignored so the defaults stand.
func WithBackpressure(maxWait, stallAfter time.Duration) AsyncOption {
	return func(w *AsyncWriter) {
		if maxWait > 0 {
			w.maxWait = maxWait
		}
		if stallAfter > 0 {
			w.stallAfter = stallAfter
		}
	}
}

// WithMetrics attaches the observability recorder used to count dropped events.
// A nil recorder is accepted; observability.Metrics is itself nil-safe, so the
// writer works unchanged in deployments without metrics wired.
func WithMetrics(m *observability.Metrics) AsyncOption {
	return func(w *AsyncWriter) { w.metrics = m }
}

// NewAsyncWriter wraps logger in a bounded async writer and starts its single
// drain goroutine. Callers must call Close to stop intake and drain the queue.
func NewAsyncWriter(logger Logger, opts ...AsyncOption) *AsyncWriter {
	w := &AsyncWriter{
		logger:       logger,
		writeTimeout: DefaultAsyncWriteTimeout,
		retryFor:     DefaultAsyncRetryFor,
		maxWait:      DefaultAsyncMaxWait,
		stallAfter:   DefaultAsyncStallAfter,
		began:        time.Now(),
		closing:      make(chan struct{}),
		done:         make(chan struct{}),
	}
	w.batch, _ = logger.(BatchLogger)
	w.progress.Store(resting)
	w.baseCtx, w.baseCancel = context.WithCancel(context.Background())
	for _, opt := range opts {
		opt(w)
	}
	if w.queue == nil {
		w.queue = make(chan queued, DefaultAsyncQueueCapacity)
	}
	w.losses.metrics = w.metrics
	w.metrics.RegisterAuditQueueDepth(w.QueueDepth)
	go w.run()
	return w
}

// run drains the queue until it is closed. Exactly one instance runs per
// writer. Reaching a flush barrier releases the Flush caller waiting on it:
// everything queued ahead of the barrier has been written by then.
func (w *AsyncWriter) run() {
	defer close(w.done)
	defer w.losses.flush()
	recording := true
	for it := range w.queue {
		events, barrier := w.collect(it)
		if len(events) > 0 {
			// A store that recorded the last events is given its time from
			// here; one that did not is still stalled.
			if recording {
				w.progressed()
			}
			if recording = w.write(events); recording {
				w.progress.Store(resting)
			}
		}
		if barrier != nil {
			close(barrier)
		}
	}
}

// collect takes what is queued behind first into one batch, up to a flush
// barrier.
func (w *AsyncWriter) collect(first queued) (events []Event, barrier chan struct{}) {
	limit := 1
	if w.batch != nil {
		limit = maxBatch
	}
	for it := first; ; {
		if it.barrier != nil {
			return events, it.barrier
		}
		events = append(events, it.event)
		if len(events) == limit {
			return events, nil
		}
		var open bool
		select {
		case it, open = <-w.queue:
			if !open {
				return events, nil
			}
		default:
			return events, nil
		}
	}
}

// write persists events and reports whether the store recorded any. A logger
// that takes no batch gets one event, once: only a BatchLogger says that
// recording an event again is safe.
func (w *AsyncWriter) write(events []Event) bool {
	if w.batch != nil {
		return w.writeBatch(events)
	}
	ctx, cancel := context.WithTimeout(w.baseCtx, w.writeTimeout)
	defer cancel()
	start := time.Now()
	err := w.logger.Log(ctx, events[0])
	reason := writeLossReason(ctx, err)
	w.metrics.RecordAuditWrite(ctx, writeResult(reason), time.Since(start))
	if err != nil {
		w.losses.add(events, reason, err)
		return false
	}
	w.progressed()
	return true
}

func (w *AsyncWriter) progressed() { w.progress.Store(int64(time.Since(w.began))) }

// Log enqueues e. In a full queue it waits for room (see AsyncWriter); an event
// that finds none is dropped, counted and logged. The caller is never failed:
// the returned error is always nil, and the signature satisfies the Logger
// contract so an AsyncWriter can wrap any Logger transparently.
func (w *AsyncWriter) Log(_ context.Context, e Event) error {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed || !w.enqueue(queued{event: e}) {
		w.losses.add([]Event{e}, observability.AuditDropQueueFull, nil)
	}
	return nil
}

// enqueue puts it on the queue, waiting for room while the store records.
func (w *AsyncWriter) enqueue(it queued) bool {
	select {
	case w.queue <- it:
		return true
	default:
	}
	until := time.Now().Add(w.maxWait)
	left := func() time.Duration { return min(w.untilStalled(), time.Until(until)) }
	for wait := left(); wait > 0; wait = left() {
		timer := time.NewTimer(wait)
		select {
		case w.queue <- it:
			timer.Stop()
			return true
		case <-w.closing:
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
	return false
}

// untilStalled is how long the store has left to record something before it is
// taken for stalled; nothing left means it is.
func (w *AsyncWriter) untilStalled() time.Duration {
	at := w.progress.Load()
	if at == resting {
		return w.stallAfter
	}
	return w.stallAfter - (time.Since(w.began) - time.Duration(at))
}

// Flush returns once every event enqueued before the call has been written to
// the store, or once ctx expires. It exists because a reader of the audit log
// may need a call's own row to be durable before it reads: provenance capture
// resolves an asset's source calls out of the audit store microseconds after
// the last of them completed, and without the barrier the newest — the one that
// actually produced the asset — is the one most likely to be missed (#1320).
//
// The barrier is an item on the same queue, so it costs one channel send and
// never reorders or delays events. A closed writer flushes nothing and returns
// nil: its queue is already drained by Close. A full queue is reported rather
// than waited on, because waiting for room would block the caller behind the
// very backlog that made the flush uncertain.
func (w *AsyncWriter) Flush(ctx context.Context) error {
	w.mu.RLock()
	if w.closed {
		w.mu.RUnlock()
		return nil
	}
	barrier := make(chan struct{})
	select {
	case w.queue <- queued{barrier: barrier}:
		w.mu.RUnlock()
	default:
		w.mu.RUnlock()
		return errors.New("audit: flush barrier not enqueued, queue full")
	}

	select {
	case <-barrier:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("audit: flush interrupted: %w", ctx.Err())
	}
}

// writeLossReason classifies a store write's error as the drop reason it
// becomes: an attempt the deadline or Close cut off is a timeout, any other
// error a failed write. Empty for a write that succeeded.
func writeLossReason(ctx context.Context, err error) string {
	switch {
	case err == nil:
		return ""
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		return observability.AuditDropTimeout
	default:
		return observability.AuditDropWriteFailed
	}
}

// auditWriteResultError is the result label of a store write that failed.
const auditWriteResultError = "error"

// writeResult is the audit_write_duration_seconds result label for a write
// that lost its event for reason: ok, error or timeout.
func writeResult(reason string) string {
	switch reason {
	case "":
		return observability.StatusOK
	case observability.AuditDropTimeout:
		return observability.AuditDropTimeout
	default:
		return auditWriteResultError
	}
}

// Dropped returns the cumulative number of lost events: queue-full drops plus
// writes that failed or were abandoned.
func (w *AsyncWriter) Dropped() int64 {
	return w.losses.total.Load()
}

// QueueDepth returns the number of events currently queued, the value
// audit_writer_queue_depth reports on a scrape (#1897); it is a point-in-time
// snapshot with no ordering guarantee.
func (w *AsyncWriter) QueueDepth() int {
	return len(w.queue)
}

// Close stops accepting new events and drains the queue, returning when the
// queue is empty or ctx expires (whichever comes first). When ctx expires with
// events still queued, baseCtx is canceled so the drain goroutine abandons the
// backlog immediately instead of writing into a store the caller is about to
// close; the abandoned events are counted as lost. Close is idempotent and safe
// to call concurrently with Log; a Log call waiting for room gives up.
func (w *AsyncWriter) Close(ctx context.Context) error {
	w.closeOnce.Do(func() { close(w.closing) })
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	close(w.queue)
	w.mu.Unlock()

	select {
	case <-w.done:
		w.baseCancel()
		return nil
	case <-ctx.Done():
		// Deadline hit with a backlog remaining: cancel in-flight and
		// queued writes so none execute against the store the caller is
		// about to tear down (issue #884).
		w.baseCancel()
		return fmt.Errorf("audit: async writer drain interrupted: %w", ctx.Err())
	}
}
