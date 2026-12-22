// Package compactor turns each window of a webhook source's raw segments into
// one Parquet file (#1870), and applies the source's retention.
//
// A window is compacted once it has ended and a grace period for segments
// still being written has passed. The compactor reads every raw segment of the
// window, and the window's previous Parquet file when there is one, removes
// duplicate event ids keeping the earliest received, writes the result as the
// window's managed resource, and registers the window's partition at that
// resource's directory. A segment written for a window after it was compacted
// makes it owed another compaction, which starts again from everything the
// window holds, so rewriting a window is idempotent.
//
// The worker claims windows under a Postgres lease, so any number of replicas
// run it and each window is compacted by one of them at a time.
package compactor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

// Results a compaction is counted under.
const (
	ResultCompacted = "compacted"
	ResultFailed    = "failed"
)

// Defaults for the worker's pacing.
const (
	DefaultPoll           = 30 * time.Second
	DefaultLease          = 10 * time.Minute
	DefaultBatch          = 4
	DefaultGrace          = 2 * time.Minute
	DefaultRetryBackoff   = time.Minute
	DefaultRetentionEvery = 10 * time.Minute
	// DefaultDeleteDelay is how long a window's files are kept after its
	// partition is unregistered (#3037). It covers the longest query the
	// platform runs, ten minutes for an export unless configured, and the
	// ten minutes the scratch catalog's documented metastore cache may go on
	// listing the partition to another coordinator.
	DefaultDeleteDelay = time.Hour
	// DefaultExpiredWindowsKept is how long the record of an expired window
	// is kept once its partition, file and segments are gone (#1904).
	DefaultExpiredWindowsKept = 90 * 24 * time.Hour
	// DefaultViewSettle is how long a compaction waits, after the view begins
	// to read a window raw, before it moves the window's compacted partition
	// (#3241): the time a query planned against the view before then takes to
	// list the partitions it reads.
	DefaultViewSettle = 10 * time.Second
	// DefaultTelemetryKept is how long the webhooks page's history is kept:
	// request counts, acknowledgement latency, the receivers' minutes and
	// the compaction runs (#2150).
	DefaultTelemetryKept = 14 * 24 * time.Hour
	// minutesKept is how long the history is kept per minute before it is
	// rolled up into hours.
	minutesKept = 48 * time.Hour
	// maxBackoff caps how long a failing window is held back.
	maxBackoff = time.Hour
)

// Tuning paces the worker. A zero field takes its default.
type Tuning struct {
	Poll           time.Duration
	Lease          time.Duration
	Batch          int
	Grace          time.Duration
	RetryBackoff   time.Duration
	RetentionEvery time.Duration
	// DeleteDelay is how long a window's files are kept after its partition is
	// unregistered, so a query already planned against them finishes.
	DeleteDelay time.Duration
	// ExpiredWindowsKept is how long an expired window's record is kept. A
	// negative value keeps them for as long as their source exists.
	ExpiredWindowsKept time.Duration
	// TelemetryKept is how long the webhooks page's history is kept, per
	// minute for its first 48 hours and per hour after.
	TelemetryKept time.Duration
	// ViewSettle is how long a compaction of a window compacted before waits,
	// once the view reads the window raw, before it moves the window's
	// partition (#3241). A negative value does not wait.
	ViewSettle time.Duration
}

func (t Tuning) withDefaults() Tuning {
	t.Poll = positive(t.Poll, DefaultPoll)
	t.Lease = positive(t.Lease, DefaultLease)
	t.Batch = positive(t.Batch, DefaultBatch)
	t.Grace = positive(t.Grace, DefaultGrace)
	t.RetryBackoff = positive(t.RetryBackoff, DefaultRetryBackoff)
	t.RetentionEvery = positive(t.RetentionEvery, DefaultRetentionEvery)
	t.DeleteDelay = positive(t.DeleteDelay, DefaultDeleteDelay)
	t.TelemetryKept = positive(t.TelemetryKept, DefaultTelemetryKept)
	if t.ExpiredWindowsKept == 0 {
		t.ExpiredWindowsKept = DefaultExpiredWindowsKept
	}
	if t.ViewSettle == 0 {
		t.ViewSettle = DefaultViewSettle
	}
	return t
}

// positive is v, or def when v is not above zero.
func positive[T int | time.Duration](v, def T) T {
	if v > 0 {
		return v
	}
	return def
}

// Deps are what the worker acts through.
type Deps struct {
	Windows   WindowStore
	Sources   Sources
	Objects   Objects
	Bucket    string
	Tables    Tables
	Resources WindowResources
	Metrics   Metrics
	Logger    *slog.Logger
	Now       func() time.Time
}

// Worker compacts windows and applies retention until stopped.
type Worker struct {
	tuning Tuning
	deps   Deps

	lastRetention time.Time
	// viewed is the sources whose view this process has written (#2140), and
	// viewsCurrent whether every source listed has been.
	viewed       map[string]bool
	viewsCurrent bool

	stop     chan struct{}
	stopOnce sync.Once
	done     chan struct{}
}

// New builds a worker. It returns nil when a dependency is missing, and a nil
// worker's Start and Stop do nothing.
func New(t Tuning, d Deps) *Worker {
	if d.Windows == nil || d.Sources == nil || d.Objects == nil || d.Tables == nil || d.Resources == nil {
		return nil
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Worker{tuning: t.withDefaults(), deps: d, viewed: map[string]bool{}, stop: make(chan struct{}), done: make(chan struct{})}
}

// Start runs the worker until Stop.
func (w *Worker) Start(ctx context.Context) {
	if w == nil {
		return
	}
	go w.run(ctx)
}

// Stop ends the worker and waits for the pass under way to finish.
func (w *Worker) Stop() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() { close(w.stop) })
	<-w.done
}

func (w *Worker) run(ctx context.Context) {
	defer close(w.done)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-w.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	busy := false
	bgloop.Run(ctx, bgloop.Loop{
		Name: bgloop.NameWebhookCompactor, Immediate: true, SpanPerUnit: true,
		Next: func() time.Duration {
			if busy {
				return 0
			}
			return w.tuning.Poll
		},
		Body: func(ctx context.Context) error {
			var err error
			busy, err = w.compactPass(ctx)
			return err
		},
	})
}

// compactPass compacts one batch of owed windows, brings each source's view up
// to its cutover (#3241), applies retention when it is due, and reports whether it found windows to compact (the cue to run again
// without waiting), returning a claim that failed so the iteration is counted
// as one that did. A window that fails to compact is recorded on its
// row and counted by webhook_compactions_total.
func (w *Worker) compactPass(ctx context.Context) (bool, error) {
	now := w.deps.Now()
	windows, err := w.deps.Windows.ClaimOwed(ctx, now.Add(-w.tuning.Grace), w.tuning.Lease, w.tuning.Batch)
	if err != nil {
		w.warn(ctx, "claiming windows", "", err)
		return false, fmt.Errorf("webhooks: claiming windows: %w", err)
	}
	w.settleRecompactions(ctx, windows)
	for _, h := range windows {
		_ = bgloop.Unit(ctx, bgloop.NameWebhookCompaction, func(ctx context.Context) error {
			return w.compactOne(ctx, h)
		})
	}
	// A cutover moves only when a window compacts, so an idle pass leaves the
	// views alone once each was written; retention brings each up to date on
	// its own interval as well.
	if len(windows) > 0 || !w.viewsCurrent {
		_ = bgloop.Unit(ctx, bgloop.NameWebhookViews, w.ReplaceViews)
	}
	if now.Sub(w.lastRetention) >= w.tuning.RetentionEvery {
		w.lastRetention = now
		_ = bgloop.Unit(ctx, bgloop.NameWebhookRetention, w.Retention)
	}
	return len(windows) > 0, nil
}

// compactOne compacts one claimed window and records the outcome, returning
// the compaction's error.
func (w *Worker) compactOne(ctx context.Context, h whstore.Window) error {
	src, err := w.deps.Sources.Get(ctx, h.Source)
	if errors.Is(err, whsource.ErrNotFound) {
		return nil
	}
	if err == nil {
		err = w.compact(ctx, src.WithDefaults(), h)
	}
	if err != nil {
		w.warn(ctx, "compacting a window", h.Source, err)
		w.metric(ctx, h.Source, ResultFailed, 0)
		hold := min(w.tuning.RetryBackoff*time.Duration(max(h.Attempts, 1)), maxBackoff)
		if rerr := w.deps.Windows.RecordFailure(ctx, h, logsan.SanitizeForLog(err.Error()), hold); rerr != nil {
			w.warn(ctx, "recording a compaction failure", h.Source, rerr)
		}
	}
	return err
}

// compact rewrites one window from everything it holds.
func (w *Worker) compact(ctx context.Context, src whsource.Source, h whstore.Window) error {
	tg, err := w.deps.Tables.TargetFor(src.Connection)
	if err != nil {
		return fmt.Errorf("resolving the source's connection: %w", err)
	}
	listed, err := w.deps.Objects.ListKeys(ctx, w.deps.Bucket, whlayout.WindowPrefix(src.Name, h.Start))
	if err != nil {
		return fmt.Errorf("listing the window's segments: %w", err)
	}
	keys := eventKeys(listed)
	began := w.deps.Now()
	held, err := w.gather(ctx, h, keys)
	if err != nil {
		return err
	}
	events := held.events
	kept, dropped := dedup(events)
	file := windowFile{resourceID: h.ResourceID, location: h.Location, bytes: held.previousBytes}
	if !unchanged(h, held, kept) {
		if file, err = w.place(ctx, tg, src, h, kept); err != nil {
			return err
		}
	}
	if err := w.deps.Windows.RecordCompacted(ctx, h, whstore.Compaction{
		Segments: len(keys), Events: int64(len(kept)), Duplicates: dropped,
		Digest: digest(keys), ResourceID: file.resourceID, Location: file.location, Bytes: file.bytes,
	}); err != nil {
		return fmt.Errorf("recording the compaction: %w", err)
	}
	w.metric(ctx, src.Name, ResultCompacted, dropped)
	w.recordRun(ctx, whstore.CompactionRun{
		Source: src.Name, WindowStart: h.Start, Segments: len(keys), Events: int64(len(kept)),
		InputBytes: held.rawBytes, DecodedBytes: heldBytes(events), OutputBytes: file.bytes,
	}, h.Start.Add(h.Length), began)
	return nil
}

// windowFile is where a compaction left a window's Parquet file.
type windowFile struct {
	resourceID, location string
	bytes                int64
}

// place writes kept as the window's Parquet file and points its partition
// there.
func (w *Worker) place(ctx context.Context, tg whtable.Target, src whsource.Source, h whstore.Window, kept []whevent.Stored) (windowFile, error) {
	data, err := encodeWindow(kept)
	if err != nil {
		return windowFile{}, err
	}
	stored, err := w.deps.Resources.Put(ctx, src, h.Start, h.ResourceID, data)
	if err != nil {
		return windowFile{}, fmt.Errorf("writing the window's resource: %w", err)
	}
	f := windowFile{resourceID: stored.ResourceID, location: w.deps.Tables.S3Location(dirOf(stored.Key)), bytes: int64(len(data))}
	if err := w.deps.Windows.RecordLocation(ctx, h, f.resourceID, f.location); err != nil {
		return windowFile{}, fmt.Errorf("recording the window's resource: %w", err)
	}
	if err := w.deps.Tables.RegisterWindow(ctx, tg, src, h.Start, f.location); err != nil {
		return windowFile{}, fmt.Errorf("registering the window's partition: %w", err)
	}
	return f, nil
}

// unchanged reports whether the window's file already holds exactly kept, so
// the compaction has nothing to write and the partition stays where it is
// (#3037). Pointing a partition elsewhere removes it and adds it again, and a
// query planned in between would read the window's raw side, which after raw
// retention holds nothing. It is so only on the first attempt since a
// compaction was recorded: an attempt that failed may have written the file and
// not registered it.
func unchanged(h whstore.Window, held heldEvents, kept []whevent.Stored) bool {
	return h.Attempts == 1 && held.previous != nil && slices.EqualFunc(held.previous, kept, func(a, b whevent.Stored) bool {
		return a.EventID == b.EventID && a.ReceivedAt.Equal(b.ReceivedAt) && a.LandedAt.Equal(b.LandedAt)
	})
}

// WindowEvents returns a window's events as its compaction keeps them, or
// would: its last Parquet file and every raw segment it holds, one event per
// event id, the earliest (#2836).
func (w *Worker) WindowEvents(ctx context.Context, _ whsource.Source, h whstore.Window) ([]whevent.Stored, error) {
	listed, err := w.deps.Objects.ListKeys(ctx, w.deps.Bucket, whlayout.WindowPrefix(h.Source, h.Start))
	if err != nil {
		return nil, fmt.Errorf("listing the window's segments: %w", err)
	}
	held, err := w.gather(ctx, h, eventKeys(listed))
	if err != nil {
		return nil, err
	}
	kept, _ := dedup(held.events)
	return kept, nil
}

// Live returns the windows of a source not yet expired.
func (w *Worker) Live(ctx context.Context, source string) ([]whstore.Window, error) {
	return w.deps.Windows.Live(ctx, source)
}

// recordRun keeps one compaction's figures for the webhooks page and reports
// them as metrics (#2150). A failure to keep them is logged; the window was
// compacted.
func (w *Worker) recordRun(ctx context.Context, run whstore.CompactionRun, windowEnd, began time.Time) {
	now := w.deps.Now()
	run.CompactedAt = now
	run.DurationMS = now.Sub(began).Milliseconds()
	run.LagSeconds = int64(now.Sub(windowEnd).Seconds())
	if w.deps.Metrics != nil {
		w.deps.Metrics.WebhookCompactionRun(ctx, run.Source, now.Sub(began), now.Sub(windowEnd), run.DecodedBytes)
	}
	if err := w.deps.Windows.RecordCompactionRun(ctx, run); err != nil {
		w.warn(ctx, "recording a compaction run", run.Source, err)
	}
}

// heldBytes is about how much memory the window's events took while it was
// compacted: each event's fields, and a fixed amount for the rest of it. The
// compactor holds a whole window at once, so this is what a window is sized
// against the memory limit by.
func heldBytes(events []whevent.Stored) int64 {
	const perEvent = 128
	var n int64
	for _, e := range events {
		n += int64(len(e.Payload) + len(e.EventID) + len(e.EventType) + len(e.Key) + len(e.ContentHash) + len(e.Replica) + perEvent)
	}
	return n
}

// heldEvents is everything a window holds.
type heldEvents struct {
	// events are its previous file's and then each raw segment's.
	events []whevent.Stored
	// previous is its previous file's alone, nil when it has none, and
	// previousBytes the file's size.
	previous      []whevent.Stored
	previousBytes int64
	// rawBytes is the size of the segments read.
	rawBytes int64
}

// gather reads the window's previous Parquet file, when it has one, and every
// raw segment.
func (w *Worker) gather(ctx context.Context, h whstore.Window, keys []string) (heldEvents, error) {
	previous, size, err := w.previous(ctx, h)
	if err != nil {
		return heldEvents{}, err
	}
	held := heldEvents{events: slices.Clone(previous), previous: previous, previousBytes: size}
	for _, key := range keys {
		data, err := w.deps.Objects.GetObject(ctx, w.deps.Bucket, key)
		if err != nil {
			return heldEvents{}, fmt.Errorf("reading segment %s: %w", key, err)
		}
		held.rawBytes += int64(len(data))
		seg, err := whevent.DecodeSegment(data)
		if err != nil {
			return heldEvents{}, fmt.Errorf("segment %s: %w", key, err)
		}
		held.events = append(held.events, seg...)
	}
	return held, nil
}

// previous reads the events of the window's last compaction, which is what
// keeps the events of segments retention has since deleted, and the size of its
// file.
func (w *Worker) previous(ctx context.Context, h whstore.Window) (events []whevent.Stored, size int64, err error) {
	if h.ResourceID == "" {
		return nil, 0, nil
	}
	key, ok, err := w.deps.Resources.Key(ctx, h.ResourceID)
	if err != nil {
		return nil, 0, fmt.Errorf("finding the window's previous file: %w", err)
	}
	if !ok {
		return nil, 0, nil
	}
	data, err := w.deps.Objects.GetObject(ctx, w.deps.Bucket, key)
	if err != nil {
		return nil, 0, fmt.Errorf("reading the window's previous file: %w", err)
	}
	events, err = decodeWindow(data)
	return events, int64(len(data)), err
}

// dedup keeps one event per event id, the earliest received (then the earliest
// written), and returns them in the order they were received.
func dedup(events []whevent.Stored) (kept []whevent.Stored, dropped int64) {
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if !a.ReceivedAt.Equal(b.ReceivedAt) {
			return a.ReceivedAt.Before(b.ReceivedAt)
		}
		return a.LandedAt.Before(b.LandedAt)
	})
	seen := make(map[string]struct{}, len(events))
	kept = make([]whevent.Stored, 0, len(events))
	for _, e := range events {
		if _, dup := seen[e.EventID]; dup {
			dropped++
			continue
		}
		seen[e.EventID] = struct{}{}
		kept = append(kept, e)
	}
	return kept, dropped
}

// eventKeys is the listed keys that hold events: the segments a compaction
// reads and its digest is computed over.
func eventKeys(listed []string) []string {
	keys := make([]string, 0, len(listed))
	for _, key := range listed {
		if whlayout.HoldsEvents(key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// digest identifies the set of segments a compaction read.
func digest(keys []string) string {
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	return hex.EncodeToString(sum[:])
}

// dirOf is the directory of an object key, with its trailing slash.
func dirOf(key string) string {
	if i := strings.LastIndexByte(key, '/'); i >= 0 {
		return key[:i+1]
	}
	return ""
}

func (w *Worker) metric(ctx context.Context, source, result string, dropped int64) {
	if w.deps.Metrics == nil {
		return
	}
	w.deps.Metrics.WebhookCompaction(ctx, source, result)
	if dropped > 0 {
		w.deps.Metrics.WebhookDuplicatesDropped(ctx, source, dropped)
	}
}

func (w *Worker) warn(ctx context.Context, what, source string, err error) {
	w.deps.Logger.WarnContext(ctx, "webhooks: "+what, "source", logsan.SanitizeForLog(source),
		"error", logsan.SanitizeForLog(err.Error()))
}
