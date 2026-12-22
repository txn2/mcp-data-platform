package compactor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

// The view every source is read through holds a cutover (#3241): windows
// before it are read from the compacted table, the rest and the windows it
// names from the raw segments (whtable.Cutover). A query reads the view's text
// once, so its two sides agree on every window, and the cutover moves only when
// the view is rewritten, which happens after the partitions it moves a window
// onto are registered:
//
//   - A window's first compaction registers its partition while the view still
//     reads it raw; the next rewrite moves the cutover past it.
//   - A window compacted again (a late segment landed in it) is named by the
//     view, and read raw, from the first rewrite after the segment, as long as
//     its raw segments were never released. The compaction waits
//     Tuning.ViewSettle after such a rewrite for queries planned against the
//     view before it, then moves the partition, and the next rewrite reads the
//     window compacted again (settleRecompactions).
//
// A pass that compacted a window rewrites the view of each source whose cutover
// moved, retention does the same for each source on its interval, and this
// process's first pass rewrites every source's (#2140): a source created by an
// earlier release keeps that release's view until something rewrites it.

// ReplaceViews brings every source's view up to its cutover: written by this
// process for the first time, or because the cutover moved. A source that fails
// is logged, does not stop the others, and is tried again on the next pass; the
// error returned joins the failures.
func (w *Worker) ReplaceViews(ctx context.Context) error {
	sources, err := w.deps.Sources.List(ctx)
	if err != nil {
		w.warn(ctx, "listing sources to replace their views", "", err)
		return fmt.Errorf("webhooks: listing sources to replace their views: %w", err)
	}
	var errs []error
	for _, src := range sources {
		if _, _, err := w.syncView(ctx, src.WithDefaults()); err != nil {
			w.warn(ctx, "replacing the view", src.Name, err)
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("webhooks: replacing views: %w", err)
	}
	w.viewsCurrent = true
	return nil
}

// syncView writes one source's view with its cutover when it moved, or when
// this process has not written it yet, and returns the cutover the view held
// before and the one it holds now.
func (w *Worker) syncView(ctx context.Context, src whsource.Source) (prev, next whstore.ViewCutover, err error) {
	tg, err := w.deps.Tables.TargetFor(src.Connection)
	if err != nil {
		return prev, next, fmt.Errorf("resolving the connection of source %s: %w", src.Name, err)
	}
	force := !w.viewed[src.Name]
	synced, err := w.deps.Windows.SyncCutover(ctx, src.Name, force, func(c whstore.ViewCutover) error {
		return w.deps.Tables.ReplaceView(ctx, tg, src, whtable.Cutover{Before: c.Before, Raw: c.Raw})
	})
	if err != nil {
		return synced.Prev, synced.Next, err
	}
	w.viewed[src.Name] = true
	return synced.Prev, synced.Next, nil
}

// settleRecompactions makes the view of each source with a window in windows
// that is compacted again read that window raw, and waits until no query
// planned before the view did can still be reading its compacted partition,
// which the compaction is about to move. A window the view cannot read raw,
// because its raw segments were released, is compacted as before #3241: a
// query planned while its partition is moved reads only what is left raw
// (see unchanged).
func (w *Worker) settleRecompactions(ctx context.Context, windows []whstore.Window) {
	bySource := map[string][]whstore.Window{}
	for _, h := range windows {
		if h.Location != "" {
			bySource[h.Source] = append(bySource[h.Source], h)
		}
	}
	var wait time.Duration
	for name, again := range bySource {
		src, err := w.deps.Sources.Get(ctx, name)
		if err != nil {
			continue
		}
		prev, next, err := w.syncView(ctx, src.WithDefaults())
		if err != nil {
			w.warn(ctx, "writing the view ahead of a compaction", name, err)
			continue
		}
		wait = max(wait, w.settleFor(again, prev, next))
	}
	sleepCtx(ctx, wait)
}

// settleFor is how long to wait before moving the partitions of windows: the
// whole of Tuning.ViewSettle for a window the view has just begun to read raw,
// what remains of it for one the view already read raw before, and nothing for
// one it does not read raw.
func (w *Worker) settleFor(windows []whstore.Window, prev, next whstore.ViewCutover) time.Duration {
	settle := w.tuning.ViewSettle
	if settle <= 0 {
		return 0
	}
	var wait time.Duration
	for _, h := range windows {
		switch {
		case !next.Names(h.Start):
		case prev.Names(h.Start):
			wait = max(wait, settle-w.deps.Now().Sub(prev.WrittenAt))
		default:
			wait = settle
		}
	}
	return wait
}

// sleepCtx waits d, or until ctx ends.
func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
