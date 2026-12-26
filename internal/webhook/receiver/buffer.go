package receiver

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
)

// segmentContentType is the media type a raw segment is written with.
const segmentContentType = "application/gzip"

// errBufferFull means admitting a request would take the source past its
// buffer limit.
var errBufferFull = errors.New("the source's buffer is full")

// errClosed means the buffer's writer has stopped.
var errClosed = errors.New("the receiver is shutting down")

// batch is one request's events, when they were admitted, and the channel
// the outcome of their write arrives on.
type batch struct {
	events   []whevent.Event
	bytes    int64
	admitted time.Time
	done     chan written
}

// written is how a batch's write ended and how long each stage of it took.
type written struct {
	err    error
	stages stages
}

// buffer holds one source's events until they are written. Writes are one at
// a time: while one is under way the next request's events wait in pending,
// and both count against the limit, so a stalled object store stops admitting
// events at the limit rather than growing without bound.
type buffer struct {
	source string
	r      *Receiver

	mu            sync.Mutex
	pending       []*batch
	pendingEvents int
	pendingBytes  int64
	inflight      int
	oldest        time.Time
	// closed is set once the writer has stopped. A buffer that is closed
	// admits nothing, because nothing would write it.
	closed bool

	kick chan struct{}
}

func newBuffer(r *Receiver, source string) *buffer {
	return &buffer{source: source, r: r, kick: make(chan struct{}, 1)}
}

// admit queues events for the next segment, or refuses them when the source
// holds limit events already.
func (b *buffer) admit(events []whevent.Event, limit int) (*batch, error) {
	var size int64
	for _, e := range events {
		size += int64(len(e.Payload))
	}
	bt := &batch{events: events, bytes: size, admitted: b.r.now(), done: make(chan written, 1)}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, errClosed
	}
	if b.pendingEvents+b.inflight+len(events) > limit {
		b.mu.Unlock()
		return nil, errBufferFull
	}
	if len(b.pending) == 0 {
		b.oldest = b.r.now()
	}
	b.pending = append(b.pending, bt)
	b.pendingEvents += len(events)
	b.pendingBytes += size
	held := b.pendingEvents + b.inflight
	b.mu.Unlock()
	b.r.metricBuffer(b.source, held)
	select {
	case b.kick <- struct{}{}:
	default:
	}
	return bt, nil
}

// run writes segments until ctx ends, then writes what is still pending so
// every waiting request is answered.
//
// An admitted request wakes the loop; it writes when the pending events are
// due and otherwise waits until they will be. Each segment write is a unit of
// work with its own span, not every wake.
func (b *buffer) run(ctx context.Context) {
	defer b.r.wg.Done()
	bgloop.Run(ctx, bgloop.Loop{
		Name: bgloop.NameWebhookSegments, Immediate: true, Wake: b.kick, SpanPerUnit: true,
		Next: b.nextWait,
		Body: func(ctx context.Context) error {
			if _, ready, _ := b.due(); !ready {
				return nil
			}
			return bgloop.Unit(ctx, bgloop.NameWebhookSegmentWrite, func(context.Context) error { return b.flush() })
		},
		Final: func(context.Context) { b.drain() },
	})
}

// nextWait is how long the loop waits before looking again: not at all when
// the pending events are due, until they are otherwise, and an hour when
// nothing is pending (an admitted request wakes it sooner).
func (b *buffer) nextWait() time.Duration {
	wait, ready, empty := b.due()
	switch {
	case ready:
		return 0
	case empty:
		return time.Hour
	}
	return wait
}

// drain writes what is pending until nothing is, then closes the buffer in
// the same critical section that found it empty, so no request is admitted
// after the last write.
func (b *buffer) drain() {
	for {
		b.mu.Lock()
		if len(b.pending) == 0 {
			b.closed = true
			b.mu.Unlock()
			return
		}
		b.mu.Unlock()
		_ = b.flush()
	}
}

// due reports how long until the pending events must be written, and whether
// they must be written now.
func (b *buffer) due() (wait time.Duration, ready, empty bool) {
	cfg, ok := b.r.sourceConfig(b.source)
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.pending) == 0 {
		return 0, false, true
	}
	if !ok {
		return 0, true, false
	}
	if b.pendingEvents >= cfg.FlushMaxEvents || b.pendingBytes >= cfg.FlushMaxBytes {
		return 0, true, false
	}
	wait = cfg.FlushInterval() - b.r.now().Sub(b.oldest)
	if wait <= 0 {
		return 0, true, false
	}
	return wait, false, false
}

// flush takes everything pending, writes one segment per window its events
// fall in, and answers every request in it, returning the write's error.
func (b *buffer) flush() error {
	b.mu.Lock()
	taken := b.pending
	b.pending = nil
	b.inflight += b.pendingEvents
	count := b.pendingEvents
	b.pendingEvents, b.pendingBytes = 0, 0
	b.mu.Unlock()
	if len(taken) == 0 {
		return nil
	}

	began := b.r.now()
	st, err := b.write(taken)
	for _, bt := range taken {
		st.buffer = began.Sub(bt.admitted)
		bt.done <- written{err: err, stages: st}
	}

	b.mu.Lock()
	b.inflight -= count
	held := b.pendingEvents + b.inflight
	b.mu.Unlock()
	b.r.metricBuffer(b.source, held)
	return err
}

// write renders the batches' events as segments, one per window of the
// source's compact_every length, and records each window, returning how long
// recording and writing took. Any failure fails every batch: a request is
// answered 202 only when all of its events are in object storage.
func (b *buffer) write(batches []*batch) (stages, error) {
	var events []whevent.Event
	for _, bt := range batches {
		events = append(events, bt.events...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), b.r.cfg.WriteTimeout)
	defer cancel()
	return b.r.writeEvents(ctx, b.source, events, func(start time.Time) string {
		return whlayout.SegmentKey(b.source, start, b.r.writer, b.r.seq.Add(1))
	})
}

// writeEvents writes a source's events as segments, one per window of the
// source's compact_every length, each under the key keyFor names for its
// window, and records each window, returning how long recording and writing
// took. It stops at the first failure.
func (r *Receiver) writeEvents(ctx context.Context, source string, events []whevent.Event, keyFor func(start time.Time) string) (stages, error) {
	length := r.window(source)
	byWindow := map[time.Time][]whevent.Event{}
	for _, e := range events {
		w := e.Window(length)
		byWindow[w] = append(byWindow[w], e)
	}
	starts := make([]time.Time, 0, len(byWindow))
	for w := range byWindow {
		starts = append(starts, w)
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
	var st stages
	for _, w := range starts {
		seg := segmentWrite{source: source, start: w, length: length, events: byWindow[w], key: keyFor(w)}
		if err := r.writeWindow(ctx, seg, &st); err != nil {
			return st, err
		}
	}
	return st, nil
}

// segmentWrite is one segment: the source and window it is filed under, its
// events, and the key it is written at.
type segmentWrite struct {
	source string
	start  time.Time
	length time.Duration
	events []whevent.Event
	key    string
}

// writeWindow writes one segment and records it against its window, adding
// how long recording and writing took to st, then queues the window's raw
// partition for registration, which never delays the answer.
//
// The window is recorded after every write, so a compaction that listed the
// window's segments while this one was being written is followed by another
// that includes it. The first write of a window by this process records it
// before the write as well, so a window whose segment is written has a row,
// and is compacted and expired like any other, even if the database is
// unreachable when the write finishes; once it has, the row exists and the
// record after each write keeps it current.
func (r *Receiver) writeWindow(ctx context.Context, seg segmentWrite, st *stages) error {
	data, err := whevent.EncodeSegment(seg.events, r.now())
	if err != nil {
		return fmt.Errorf("encoding the segment: %w", err)
	}
	if r.needsMark(seg.source, seg.start) {
		if err := r.mark(ctx, seg, 0, 0, st); err != nil {
			return err
		}
		r.markedWindow(seg.source, seg.start)
	}
	began := r.now()
	err = r.cfg.Objects.PutObject(ctx, r.cfg.Bucket, seg.key, data, segmentContentType)
	st.put += r.now().Sub(began)
	if err != nil {
		return fmt.Errorf("writing segment: %w", err)
	}
	r.metricSegment(seg.source)
	r.tallyWritten(len(seg.events), len(data))
	if r.cfg.Metrics != nil {
		r.cfg.Metrics.WebhookWritten(ctx, seg.source, len(seg.events), len(data))
	}
	if err := r.mark(ctx, seg, int64(len(data)), int64(len(seg.events)), st); err != nil {
		return err
	}
	r.queueRawWindow(seg.source, seg.start)
	return nil
}

// mark records the bytes and events written for seg against its window, adding
// how long that took to st.
func (r *Receiver) mark(ctx context.Context, seg segmentWrite, bytes, events int64, st *stages) error {
	began := r.now()
	err := r.cfg.Recorder.MarkSegment(ctx, whstore.SegmentMark{Source: seg.source, Start: seg.start, Length: seg.length, Bytes: bytes, Events: events})
	st.mark += r.now().Sub(began)
	if err != nil {
		return fmt.Errorf("recording segment: %w", err)
	}
	return nil
}

// window is the length of a source's compaction window at the moment its
// segment is written. A source removed while its events were buffered keeps
// the default, so the events already acknowledged to nobody are still filed.
func (r *Receiver) window(name string) time.Duration {
	cfg, _ := r.sourceConfig(name)
	return cfg.Window()
}

// sourceConfig returns a source's current settings, or false when it is no
// longer served.
func (r *Receiver) sourceConfig(name string) (whsource.Config, bool) {
	s, ok := r.lookup(name)
	return s.Config, ok
}
