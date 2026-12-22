package compactor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

// Retention applies every source's retention, and prunes request counts no
// page reads any more.
//
// Retention has two settings. A compacted window's raw segments are deleted once
// the last of them is older than raw retention and the view reads the window
// compacted (#3241); a window owed a compaction is never touched, so no event
// is deleted before it is in a Parquet file. A
// whole window is removed once it is older than compacted retention, and
// recorded as expired.
//
// Either way the window's partition is unregistered first, and its files are
// deleted by a pass that runs at least Tuning.DeleteDelay later (#3037): a
// query planned while the partition was there opens its files until it ends, and
// one planned after does not know them. Each step is recorded in the platform
// database, so a pass that stops part-way is finished by the next. Each failure
// is logged, does not stop the steps after it, and is returned joined with the
// others.
//
// The raw table's partitions are kept by name from the window records, never
// by listing the table's location (#2133): a window whose segments go has its
// raw partition unregistered, and a window a segment landed in since the
// previous pass is registered, which covers one the receiver could not
// register and one a late segment reopened. What a pass costs is the windows
// that changed, not everything raw retention keeps.
func (w *Worker) Retention(ctx context.Context) error {
	sources, err := w.deps.Sources.List(ctx)
	if err != nil {
		w.warn(ctx, "listing sources for retention", "", err)
		return fmt.Errorf("webhooks: listing sources for retention: %w", err)
	}
	var errs []error
	for _, src := range sources {
		src = src.WithDefaults()
		if err := w.retainSource(ctx, src); err != nil {
			w.warn(ctx, "applying retention", src.Name, err)
			errs = append(errs, err)
		}
	}
	if err := w.deps.Windows.RollupTelemetry(ctx, w.deps.Now().Add(-minutesKept)); err != nil {
		w.warn(ctx, "rolling up the webhook history", "", err)
		errs = append(errs, err)
	}
	if err := w.deps.Windows.PruneCounts(ctx, w.deps.Now().Add(-w.tuning.TelemetryKept)); err != nil {
		w.warn(ctx, "pruning the webhook history", "", err)
		errs = append(errs, err)
	}
	// An expired window's record outlives everything it described, and
	// one is added per source per window; past this age it is removed
	// (#1904). A window is chosen by when its events were received, so
	// no segment can land in one this old.
	if keep := w.tuning.ExpiredWindowsKept; keep > 0 {
		if _, err := w.deps.Windows.DeleteExpired(ctx, w.deps.Now().Add(-keep)); err != nil {
			w.warn(ctx, "deleting expired window records", "", err)
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("webhooks: retention: %w", err)
	}
	return nil
}

// windowStep is one retention step over one window.
type windowStep func(ctx context.Context, tg whtable.Target, src whsource.Source, h whstore.Window) error

// eachWindow runs step over windows, stopping at the first failure. A window
// that changed after it was chosen is left for the next pass.
func (w *Worker) eachWindow(ctx context.Context, tg whtable.Target, src whsource.Source, windows []whstore.Window, step windowStep) error {
	for _, h := range windows {
		err := step(ctx, tg, src, h)
		if errors.Is(err, whstore.ErrChanged) {
			w.deps.Logger.InfoContext(ctx, "webhooks: a window changed while retention was at work on it; the next pass reads it again",
				"source", logsan.SanitizeForLog(src.Name), "window", h.Start)
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// retainSource applies one source's retention.
func (w *Worker) retainSource(ctx context.Context, src whsource.Source) error {
	tg, err := w.deps.Tables.TargetFor(src.Connection)
	if err != nil {
		return fmt.Errorf("resolving the source's connection: %w", err)
	}
	if err := w.deleteReleased(ctx, tg, src); err != nil {
		return err
	}
	now := w.deps.Now()
	if keep := src.Config.CompactedRetention(); keep > 0 {
		if err := w.expireBefore(ctx, tg, src, now.Add(-keep)); err != nil {
			return err
		}
	}
	// Raw segments are released only below the cutover the view was last
	// written with (#3241); bringing the view up to date first lets this pass
	// release what the windows compacted since allow. A view that cannot be
	// written leaves the stored cutover where it was, which is never ahead of
	// the view.
	if _, _, err := w.syncView(ctx, src); err != nil {
		w.warn(ctx, "writing the view ahead of raw retention", src.Name, err)
	}
	if err := w.releaseRawBefore(ctx, tg, src, now.Add(-src.Config.RawRetention())); err != nil {
		return err
	}
	return w.registerRawSince(ctx, tg, src, now.Add(-w.rawLookback()))
}

// rawLookback is how far back a pass registers the raw partitions of windows
// a segment landed in: two retention intervals, so a pass that failed or was
// skipped is covered by the next. Each window in it costs a call on the
// catalog's metastore, so it is no longer than that.
func (w *Worker) rawLookback() time.Duration {
	return 2 * w.tuning.RetentionEvery
}

// registerRawSince registers the raw partition of every window of src that
// holds segments written since since. Registering one already registered is
// not an error.
func (w *Worker) registerRawSince(ctx context.Context, tg whtable.Target, src whsource.Source, since time.Time) error {
	windows, err := w.deps.Windows.RawRegistrable(ctx, src.Name, since)
	if err != nil {
		return fmt.Errorf("reading the windows to register: %w", err)
	}
	for _, h := range windows {
		if err := w.deps.Tables.RegisterRawWindow(ctx, tg, src, h.Start); err != nil {
			return fmt.Errorf("registering the raw window: %w", err)
		}
	}
	return nil
}

// deleteReleased deletes the files of every window of src whose partitions were
// unregistered at least DeleteDelay ago.
func (w *Worker) deleteReleased(ctx context.Context, tg whtable.Target, src whsource.Source) error {
	expired, err := w.deps.Windows.ExpiryDeletable(ctx, src.Name, w.tuning.DeleteDelay)
	if err != nil {
		return fmt.Errorf("reading the expired windows whose files may go: %w", err)
	}
	if err := w.eachWindow(ctx, tg, src, expired, w.deleteExpired); err != nil {
		return err
	}
	raw, err := w.deps.Windows.RawDeletable(ctx, src.Name, w.tuning.DeleteDelay)
	if err != nil {
		return fmt.Errorf("reading the windows whose segments may go: %w", err)
	}
	return w.eachWindow(ctx, tg, src, raw, w.deleteCompactedRaw)
}

// expireBefore unregisters every window of src that ended before cutoff. A
// compacted window's raw partition goes in one pass and its compacted one in a
// pass at least DeleteDelay later, by which time every query planned while the
// raw one was listed has finished. Taken together, a query running across both
// counted the window twice: from the compacted partition it had listed, and from
// the raw one, once the view no longer found the window compacted.
func (w *Worker) expireBefore(ctx context.Context, tg whtable.Target, src whsource.Source, cutoff time.Time) error {
	raw, err := w.deps.Windows.ExpiryRawReleasable(ctx, src.Name, cutoff)
	if err != nil {
		return fmt.Errorf("reading the windows whose raw partition goes first: %w", err)
	}
	if err := w.eachWindow(ctx, tg, src, raw, w.unregisterRaw); err != nil {
		return err
	}
	expired, err := w.deps.Windows.Expirable(ctx, src.Name, cutoff, w.tuning.DeleteDelay)
	if err != nil {
		return fmt.Errorf("reading the windows to expire: %w", err)
	}
	return w.eachWindow(ctx, tg, src, expired, w.unregister)
}

// releaseRawBefore unregisters the raw partition of every compacted window of
// src whose last segment was written before cutoff. A window whose segments are
// no longer the set its compaction read is left for the compaction it is owed.
func (w *Worker) releaseRawBefore(ctx context.Context, tg whtable.Target, src whsource.Source, cutoff time.Time) error {
	raw, err := w.deps.Windows.RawReleasable(ctx, src.Name, cutoff)
	if err != nil {
		return fmt.Errorf("reading the windows to release: %w", err)
	}
	return w.eachWindow(ctx, tg, src, raw, w.releaseRaw)
}

// releaseRaw unregisters a compacted window's raw partition. The window is
// served from its Parquet file, so the view answers the same before and after.
func (w *Worker) releaseRaw(ctx context.Context, tg whtable.Target, src whsource.Source, h whstore.Window) error {
	if _, ok, err := w.compactedKeys(ctx, src, h); err != nil || !ok {
		return err
	}
	return w.unregisterRaw(ctx, tg, src, h)
}

// unregisterRaw unregisters a window's raw partition and records when.
func (w *Worker) unregisterRaw(ctx context.Context, tg whtable.Target, src whsource.Source, h whstore.Window) error {
	if err := w.deps.Tables.UnregisterRawWindow(ctx, tg, src, h.Start); err != nil {
		return fmt.Errorf("unregistering the raw window: %w", err)
	}
	if err := w.deps.Windows.MarkRawUnregistered(ctx, h); err != nil {
		return fmt.Errorf("recording the raw window unregistered: %w", err)
	}
	return nil
}

// deleteCompactedRaw deletes a released window's raw segments.
func (w *Worker) deleteCompactedRaw(ctx context.Context, _ whtable.Target, src whsource.Source, h whstore.Window) error {
	keys, ok, err := w.compactedKeys(ctx, src, h)
	if err != nil || !ok {
		return err
	}
	if err := w.deleteKeys(ctx, keys); err != nil {
		return err
	}
	if err := w.deps.Windows.MarkRawDeleted(ctx, h); err != nil {
		return fmt.Errorf("recording the segments deleted: %w", err)
	}
	return nil
}

// compactedKeys lists a compacted window's raw segments, and reports whether
// they are the ones its current compaction read (#2151). The window was chosen
// before the listing, so a segment written in between is in the listing and in
// no Parquet file: its writer records it against the window after the put,
// which may not have happened yet, so the window's generation cannot be relied
// on to show it. The digest can: a listing holding any segment the compaction
// did not read does not match. A segment written after the listing is not
// deleted; it records itself against the window, which makes the window owed
// another compaction.
//
// A listing that does not match with no segment recorded since is also what a
// pass stopped part-way through deleting the segments leaves (#3037). What is
// left cannot be told from a segment in no Parquet file without reading it, so
// the window is made owed a compaction, which reads it, and is released after.
// With no segment left there is nothing to read, and nothing to keep.
func (w *Worker) compactedKeys(ctx context.Context, src whsource.Source, h whstore.Window) (keys []string, current bool, err error) {
	keys, err = w.deps.Objects.ListKeys(ctx, w.deps.Bucket, whlayout.WindowPrefix(src.Name, h.Start))
	if err != nil {
		return nil, false, fmt.Errorf("listing the window's segments: %w", err)
	}
	read, recorded, err := w.deps.Windows.CompactedDigest(ctx, h)
	if err != nil {
		return nil, false, fmt.Errorf("reading the window's compaction: %w", err)
	}
	segments := eventKeys(keys)
	if recorded && (len(segments) == 0 || read == digest(segments)) {
		return keys, true, nil
	}
	w.deps.Logger.InfoContext(ctx, "webhooks: raw segments kept, the window holds segments its compaction did not read",
		"source", logsan.SanitizeForLog(src.Name), "window", h.Start)
	if !recorded {
		return nil, false, nil
	}
	if err := w.deps.Windows.OweCompaction(ctx, h); err != nil {
		return nil, false, fmt.Errorf("recording the window owed a compaction: %w", err)
	}
	return nil, false, nil
}

// unregister takes a window out of the source's table. A compacted window's raw
// partition is already gone (expireBefore), so it leaves the table in one step,
// and never through its raw segments, which may be only some of its events.
func (w *Worker) unregister(ctx context.Context, tg whtable.Target, src whsource.Source, h whstore.Window) error {
	if err := w.dropPartitions(ctx, tg, src, h); err != nil {
		return err
	}
	if err := w.deps.Windows.MarkUnregistered(ctx, h); err != nil {
		return fmt.Errorf("recording the window unregistered: %w", err)
	}
	return nil
}

// dropPartitions unregisters a window's raw and compacted partitions.
func (w *Worker) dropPartitions(ctx context.Context, tg whtable.Target, src whsource.Source, h whstore.Window) error {
	if err := w.deps.Tables.UnregisterRawWindow(ctx, tg, src, h.Start); err != nil {
		return fmt.Errorf("unregistering the raw window: %w", err)
	}
	if err := w.deps.Tables.UnregisterWindow(ctx, tg, src, h.Start); err != nil {
		return fmt.Errorf("unregistering the window: %w", err)
	}
	return nil
}

// deleteExpired deletes what an unregistered window left: its resource and its
// raw segments, every one of which goes whether or not it was compacted. The
// partitions are unregistered again first, which covers a window a release
// before this one recorded as unregistered with its raw partition still there.
func (w *Worker) deleteExpired(ctx context.Context, tg whtable.Target, src whsource.Source, h whstore.Window) error {
	if err := w.dropPartitions(ctx, tg, src, h); err != nil {
		return err
	}
	if h.ResourceID != "" {
		if err := w.deps.Resources.Delete(ctx, h.ResourceID); err != nil {
			return fmt.Errorf("deleting the window's resource: %w", err)
		}
	}
	if err := w.deleteRaw(ctx, src, h); err != nil {
		return err
	}
	if err := w.deps.Windows.MarkExpired(ctx, h); err != nil {
		return fmt.Errorf("recording the window expired: %w", err)
	}
	return nil
}

// deleteRaw deletes the raw segments of one window that exist now: an expired
// window's, every one of which goes whether or not it was compacted.
func (w *Worker) deleteRaw(ctx context.Context, src whsource.Source, h whstore.Window) error {
	keys, err := w.deps.Objects.ListKeys(ctx, w.deps.Bucket, whlayout.WindowPrefix(src.Name, h.Start))
	if err != nil {
		return fmt.Errorf("listing the window's segments: %w", err)
	}
	return w.deleteKeys(ctx, keys)
}

// deleteKeys deletes the listed objects.
func (w *Worker) deleteKeys(ctx context.Context, keys []string) error {
	for _, key := range keys {
		if err := w.deps.Objects.DeleteObject(ctx, w.deps.Bucket, key); err != nil {
			return fmt.Errorf("deleting segment %s: %w", key, err)
		}
	}
	return nil
}
