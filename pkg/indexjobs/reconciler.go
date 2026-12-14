package indexjobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
)

// Reconciler is the gap-detection backstop. The producer path
// (consumer write paths enqueue jobs) is the primary trigger for
// indexing work; the reconciler covers the cases the producer
// misses:
//
//   - A source row was written before the embedding provider was
//     configured, so no producer job ran.
//   - A producer job ran, failed terminally, and the operator never
//     noticed.
//   - A backup/restore brought source rows back without vectors.
//   - The kind's vector table was manually pruned for debugging.
//
// Unlike the api-catalog precursor (one SQL statement against one
// pair of tables), gap detection here is per kind: the indexed
// count lives in each kind's own vector table, so each Sink owns
// its FindGaps query. The reconciler walks every registered Sink,
// asks for the source ids that need (re)indexing, and enqueues a
// reconciler job for each. The partial unique index on index_jobs
// makes the enqueue idempotent across pods running the sweep in
// lock-step.
type Reconciler struct {
	store    Store
	registry *Registry
	interval time.Duration
	obs      observe
	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
	started  atomic.Bool
}

// ReconcilerOption configures a Reconciler at construction time.
type ReconcilerOption func(*Reconciler)

// WithReconcilerObserver reports, per sweep and kind, the gaps left unqueued
// because their unit is parked.
func WithReconcilerObserver(o Observer) ReconcilerOption {
	return func(r *Reconciler) {
		r.obs = observe{o: o}
	}
}

// NewReconciler constructs a Reconciler. interval=0 selects
// ReconcilerInterval.
func NewReconciler(store Store, registry *Registry, interval time.Duration, opts ...ReconcilerOption) *Reconciler {
	if interval <= 0 {
		interval = ReconcilerInterval
	}
	r := &Reconciler{
		store:    store,
		registry: registry,
		interval: interval,
		stopCh:   make(chan struct{}),
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Start begins the periodic reconciliation loop. The first sweep
// runs immediately so a freshly-booted pod converges any gaps
// before its workers go idle.
func (r *Reconciler) Start(_ context.Context) {
	if !r.started.CompareAndSwap(false, true) {
		return
	}
	r.wg.Add(1)
	go r.run() // #nosec G118 -- background goroutine; ctx is created per-iteration inside the loop
}

// Stop signals shutdown and waits for the goroutine.
func (r *Reconciler) Stop() {
	r.stopOnce.Do(func() { close(r.stopCh) })
	r.wg.Wait()
}

func (r *Reconciler) run() {
	defer r.wg.Done()
	bgloop.Run(context.Background(), bgloop.Loop{
		Name: bgloop.NameIndexJobReconciler, Every: r.interval, Immediate: true, Stop: r.stopCh,
		Body: r.reconcileOnce,
	})
}

// reconcileOnce sweeps every registered Sink for gaps and enqueues
// a reconciler job per gap. A Sink whose FindGaps errors is logged
// and skipped; the other kinds still converge, and the next tick
// retries the failed kind. The failures are returned joined, so the
// iteration is counted as one that failed.
//
// Every kind's gaps are read before any is enqueued, and the kinds with the
// fewest are enqueued first: a kind with a long backlog (every recorded call,
// when an embedder is first configured) uses what time the others leave.
func (r *Reconciler) reconcileOnce(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, r.interval/2)
	defer cancel()
	parked := r.parkedUnits(ctx)
	t := &sweepTally{deferredByKind: map[string]int{}}
	for _, g := range r.findGaps(ctx, t) {
		r.enqueueGaps(ctx, g, parked, t)
	}
	if t.total > 0 {
		slog.InfoContext(ctx, "indexjobs: reconciler enqueued gap jobs", "count", t.total)
	}
	if t.deferred > 0 {
		slog.InfoContext(ctx, "indexjobs: reconciler deferred parked units", "count", t.deferred)
	}
	r.obs.deferred(ctx, t.deferredByKind)
	if err := errors.Join(t.errs...); err != nil {
		return fmt.Errorf("indexjobs: reconciler: %w", err)
	}
	return nil
}

// sweepTally is what one reconciler sweep did across its sinks.
type sweepTally struct {
	total, deferred int
	deferredByKind  map[string]int
	errs            []error
}

// kindGaps is the source ids of one kind that need (re)indexing.
type kindGaps struct {
	kind string
	ids  []string
}

// findGaps returns each kind's gaps, the kind with the fewest first. A kind
// whose gaps cannot be read is recorded on t and left out.
func (r *Reconciler) findGaps(ctx context.Context, t *sweepTally) []kindGaps {
	sinks := r.registry.Sinks()
	found := make([]kindGaps, 0, len(sinks))
	for _, sink := range sinks {
		ids, err := sink.FindGaps(ctx)
		if err != nil {
			slog.WarnContext(ctx, "indexjobs: reconciler FindGaps failed",
				logKeySourceKind, sink.Kind(), logKeyError, err)
			t.errs = append(t.errs, fmt.Errorf("finding the gaps of kind %s: %w", sink.Kind(), err))
			continue
		}
		found = append(found, kindGaps{kind: sink.Kind(), ids: ids})
	}
	slices.SortStableFunc(found, func(a, b kindGaps) int { return len(a.ids) - len(b.ids) })
	return found
}

// enqueueGaps enqueues a reconciler job for each of one kind's gaps that is
// not parked, recording what it did on t. It stops when the sweep's time is
// up, and reports its failures once, however many gaps they left: the next
// sweep finds them again.
func (r *Reconciler) enqueueGaps(ctx context.Context, g kindGaps, parked map[Key]struct{}, t *sweepTally) {
	var first error
	left := 0
	for i, id := range g.ids {
		key := Key{SourceKind: g.kind, SourceID: id}
		if _, ok := parked[key]; ok {
			t.deferred++
			t.deferredByKind[key.SourceKind]++
			continue
		}
		created, err := r.store.Enqueue(ctx, key, TriggerReconciler)
		if err == nil {
			if created {
				t.total++
			}
			continue
		}
		if first == nil {
			first = err
		}
		if ctx.Err() != nil {
			left += len(g.ids) - i
			break
		}
		left++
	}
	if first != nil {
		slog.WarnContext(ctx, "indexjobs: reconciler left gaps for the next sweep",
			logKeySourceKind, g.kind, "count", left, logKeyError, first)
		t.errs = append(t.errs, fmt.Errorf("enqueueing the gaps of kind %s: %w", g.kind, first))
	}
}

// parkedUnits returns the units this sweep must not re-queue, keyed for
// O(1) lookup. One query covers every kind, so the cost is one read per
// sweep rather than one per gap.
//
// Two deliberate degradations, both toward re-queueing rather than
// withholding work:
//
//   - A read failure returns an empty set, which re-queues every gap.
//     Closing gaps is the sweep's job; losing one tick of deferral is a
//     far smaller fault than skipping reconciliation.
//   - The scan is bounded by parkScanLimit. Its predicate already narrows
//     to units carrying ParkThreshold open failures, so the bound is a
//     backstop against a pathological corpus, and the query's key ordering
//     keeps the same units deferred across sweeps rather than rotating.
func (r *Reconciler) parkedUnits(ctx context.Context) map[Key]struct{} {
	candidates, err := r.store.ParkCandidates(ctx, ParkThreshold, parkScanLimit)
	if err != nil {
		slog.WarnContext(ctx, "indexjobs: reconciler park scan failed; re-queueing every gap this sweep",
			logKeyError, err)
		return nil
	}
	now := time.Now()
	parked := make(map[Key]struct{}, len(candidates))
	for _, c := range candidates {
		if until, ok := c.ParkedUntil(); ok && until.After(now) {
			parked[c.Key] = struct{}{}
		}
	}
	return parked
}
