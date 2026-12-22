package whstore

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Retention takes a window's files away in two steps (#3037): its partition is
// unregistered and the time recorded, and its files are deleted by a pass that
// runs at least a delay later, so a query planned against the partition has
// finished. Each time is the database's, so replicas whose clocks differ agree
// on it, and one recorded before the window's last segment is void: the segment
// may have had the partition registered again, so the step starts over.

// windowColumns are the columns scanWindows reads.
const windowColumns = `source, window_start, window_seconds, generation, resource_id, location, attempts`

// RawReleasable returns the windows of source whose raw partition may be
// unregistered: compacted at the generation they now hold, so every segment's
// events are in the Parquet file, whose last segment was written at or before
// cutoff, and not released since. A window owed a compaction is never
// returned, which is what keeps retention from deleting an event that has not
// been compacted. Nor is a window the source's view still reads raw (#3241):
// one starting at or after the cutover the view was last written with, or one
// that cutover names, or any window of a source whose view has no stored
// cutover yet. The stored cutover is never ahead of the view (SyncCutover).
func (s *Store) RawReleasable(ctx context.Context, source string, cutoff time.Time) ([]Window, error) {
	return s.windows(ctx,
		`SELECT `+windowColumns+`
		   FROM webhook_windows
		  WHERE source = $1
		    AND expired_at IS NULL
		    AND unregistered_at IS NULL
		    AND compacted_at IS NOT NULL
		    AND generation = compacted_generation
		    AND last_segment_at <= $2
		    AND (raw_deleted_at IS NULL OR raw_deleted_at < last_segment_at)
		    AND (raw_unregistered_at IS NULL OR raw_unregistered_at < last_segment_at)
		    AND EXISTS (SELECT 1 FROM webhook_view_cutovers c
		                 WHERE c.source = webhook_windows.source
		                   AND webhook_windows.window_start < c.before_start
		                   AND NOT webhook_windows.window_start = ANY(c.raw_windows))
		  ORDER BY window_start`,
		source, cutoff.UTC())
}

// RawDeletable returns the windows of source whose raw partition was
// unregistered at least delay ago, whose segments are still to be deleted and
// which nothing has landed in since.
func (s *Store) RawDeletable(ctx context.Context, source string, delay time.Duration) ([]Window, error) {
	return s.windows(ctx,
		`SELECT `+windowColumns+`
		   FROM webhook_windows
		  WHERE source = $1
		    AND expired_at IS NULL
		    AND unregistered_at IS NULL
		    AND generation = compacted_generation
		    AND raw_unregistered_at >= last_segment_at
		    AND raw_unregistered_at <= NOW() - make_interval(secs => $2)
		    AND (raw_deleted_at IS NULL OR raw_deleted_at < raw_unregistered_at)
		  ORDER BY window_start`,
		source, delay.Seconds())
}

// RawRegistrable returns the windows of source that hold raw segments, not
// expired or being expired, whose last segment was written at or after since:
// the windows a retention pass makes sure the raw table lists (#2133). A window
// whose segments were released is included again once a segment lands in it
// after the release.
func (s *Store) RawRegistrable(ctx context.Context, source string, since time.Time) ([]Window, error) {
	return s.windows(ctx,
		`SELECT `+windowColumns+`
		   FROM webhook_windows
		  WHERE source = $1
		    AND expired_at IS NULL
		    AND unregistered_at IS NULL
		    AND last_segment_at >= $2
		    AND (raw_deleted_at IS NULL OR raw_deleted_at < last_segment_at)
		    AND (raw_unregistered_at IS NULL OR raw_unregistered_at < last_segment_at)
		  ORDER BY window_start`,
		source, since.UTC())
}

// ExpiryRawReleasable returns the windows of source that ended at or before
// cutoff and are served from a compacted partition while their raw one may still
// be listed. The raw one goes first, a delay before the other (#3240): a view
// written before #3241 read the compacted partitions twice, once for their rows
// and once to leave their windows out of the raw side, and a query that made
// those reads on either side of both steps would count the window from each.
// The cutover view reads a window below its cutover from the compacted side
// alone, so the order is harmless there. A window a compaction holds is left
// until the claim ends.
func (s *Store) ExpiryRawReleasable(ctx context.Context, source string, cutoff time.Time) ([]Window, error) {
	return s.windows(ctx,
		`SELECT `+windowColumns+`
		   FROM webhook_windows
		  WHERE source = $1
		    AND window_start + make_interval(secs => window_seconds) <= $2
		    AND expired_at IS NULL
		    AND unregistered_at IS NULL
		    AND compacted_at IS NOT NULL
		    AND (raw_unregistered_at IS NULL OR raw_unregistered_at < last_segment_at)
		    AND (claimed_until IS NULL OR claimed_until < NOW())
		  ORDER BY window_start`,
		source, cutoff.UTC())
}

// Expirable returns the windows of source that ended at or before cutoff and
// whose partitions are still to be unregistered, and the ones whose expiry has
// begun and has to begin again: a segment landed since, or RestartReleases was
// called, so the raw partition may be back and has to go before the view serves
// it. An expiry that has begun is finished whatever the cutoff is now. A window
// a compaction holds is left until the claim ends, since that compaction would
// register its partition again. A compacted window is returned once its raw
// partition has been gone for delay (see ExpiryRawReleasable); one never
// compacted is served from the raw side alone, so it has nothing to wait for.
func (s *Store) Expirable(ctx context.Context, source string, cutoff time.Time, delay time.Duration) ([]Window, error) {
	return s.windows(ctx,
		`SELECT `+windowColumns+`
		   FROM webhook_windows
		  WHERE source = $1
		    AND (window_start + make_interval(secs => window_seconds) <= $2 OR (unregistered_at IS NOT NULL AND expired_at IS NULL))
		    AND (expired_at IS NULL OR last_segment_at > expired_at)
		    AND (unregistered_at IS NULL OR unregistered_at < last_segment_at)
		    AND (compacted_at IS NULL OR unregistered_at IS NOT NULL
		         OR (raw_unregistered_at >= last_segment_at AND raw_unregistered_at <= NOW() - make_interval(secs => $3)))
		    AND (claimed_until IS NULL OR claimed_until < NOW())
		  ORDER BY window_start`,
		source, cutoff.UTC(), delay.Seconds())
}

// ExpiryDeletable returns the windows of source whose partitions were
// unregistered at least delay ago and whose files are still to be deleted. It
// does not ask again whether the window is past retention: one the table has
// stopped serving is finished, even when the setting was raised since.
func (s *Store) ExpiryDeletable(ctx context.Context, source string, delay time.Duration) ([]Window, error) {
	return s.windows(ctx,
		`SELECT `+windowColumns+`
		   FROM webhook_windows
		  WHERE source = $1
		    AND unregistered_at >= last_segment_at
		    AND unregistered_at <= NOW() - make_interval(secs => $2)
		    AND (expired_at IS NULL OR expired_at < unregistered_at)
		  ORDER BY window_start`,
		source, delay.Seconds())
}

// Live returns every window of source not yet expired, oldest first: the
// windows whose events the source's table serves (#2836).
func (s *Store) Live(ctx context.Context, source string) ([]Window, error) {
	return s.windows(ctx,
		`SELECT `+windowColumns+`
		   FROM webhook_windows
		  WHERE source = $1 AND expired_at IS NULL
		  ORDER BY window_start`,
		source)
}

// DeleteExpired removes the records of windows expired before before, and
// reports how many it removed. An expired window's partition, file and raw
// segments are already gone; the record is kept until then only so a pass can
// tell the window was handled (#1904).
func (s *Store) DeleteExpired(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM webhook_windows WHERE expired_at IS NOT NULL AND expired_at < $1 AND last_segment_at <= expired_at`,
		before.UTC())
	if err != nil {
		return 0, fmt.Errorf("deleting expired webhook windows: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// CompactedDigest returns the digest of the segments the last compaction of w
// read, and whether that compaction is still current: no segment has been
// recorded against the window since. Retention reads it after listing a
// window's segments and deletes them only when the listing is the set the
// compaction read (#2151).
func (s *Store) CompactedDigest(ctx context.Context, w Window) (digest string, current bool, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT digest, compacted_at IS NOT NULL AND generation = compacted_generation
		   FROM webhook_windows
		  WHERE source = $1 AND window_start = $2`,
		w.Source, w.Start.UTC()).Scan(&digest, &current)
	if err != nil {
		return "", false, fmt.Errorf("reading the webhook window's compaction: %w", err)
	}
	return digest, current, nil
}

// ErrChanged is a retention step refused because the window changed after it was
// chosen: a segment landed in it, a compaction claimed it, or it is gone. The
// next pass reads it again.
var ErrChanged = errors.New("the webhook window changed while retention was at work on it")

// MarkRawUnregistered records that a window's raw partition was removed from
// the raw table. Its segments are deleted once the delay has passed.
func (s *Store) MarkRawUnregistered(ctx context.Context, w Window) error {
	return s.stamp(ctx, `UPDATE webhook_windows SET raw_unregistered_at = NOW()`+unchangedWindow, w)
}

// MarkRawDeleted records that a window's raw segments were deleted. The raw
// tally is zeroed with them.
func (s *Store) MarkRawDeleted(ctx context.Context, w Window) error {
	return s.stamp(ctx, `UPDATE webhook_windows SET raw_deleted_at = NOW(), raw_bytes = 0, raw_segments = 0`+unchangedWindow, w)
}

// MarkUnregistered records that a window's partitions were removed from both
// tables, which begins its expiry: from here on it is not compacted or
// registered again, and its files are deleted once the delay has passed. It is
// refused while a compaction holds the window.
func (s *Store) MarkUnregistered(ctx context.Context, w Window) error {
	return s.stamp(ctx, `UPDATE webhook_windows SET unregistered_at = NOW()`+unchangedWindow+` AND (claimed_until IS NULL OR claimed_until < NOW())`, w)
}

// MarkExpired records that a window is gone: its partitions, its resource and
// its raw segments.
func (s *Store) MarkExpired(ctx context.Context, w Window) error {
	return s.stamp(ctx, `UPDATE webhook_windows SET expired_at = NOW(), resource_id = '', location = ''`+unchangedWindow, w)
}

// OweCompaction makes a compacted window owed another compaction: its raw
// segments are not the ones its last one read, though no segment was recorded
// since. That is what a pass stopped part-way through deleting them leaves. The
// compaction reads what is there, and the release starts from that.
func (s *Store) OweCompaction(ctx context.Context, w Window) error {
	return s.stamp(ctx, `UPDATE webhook_windows SET generation = generation + 1`+unchangedWindow+` AND generation = compacted_generation`, w)
}

// RestartReleases voids the recorded unregistering of every window of source
// whose files are not deleted yet, so the next pass does it again and the delay
// is counted from there. It is for a write that puts the partitions back by
// listing the files, as a full partition sync does.
func (s *Store) RestartReleases(ctx context.Context, source string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE webhook_windows
		    SET raw_unregistered_at = CASE WHEN raw_unregistered_at IS NULL THEN NULL ELSE '-infinity'::timestamptz END,
		        unregistered_at = CASE WHEN unregistered_at IS NULL THEN NULL ELSE '-infinity'::timestamptz END
		  WHERE source = $1
		    AND (unregistered_at > COALESCE(expired_at, '-infinity'::timestamptz)
		         OR (expired_at IS NULL AND raw_unregistered_at > COALESCE(raw_deleted_at, '-infinity'::timestamptz)))`,
		source)
	if err != nil {
		return fmt.Errorf("restarting webhook releases: %w", err)
	}
	return nil
}

// unchangedWindow picks a window, provided no segment was recorded against it
// since it was read.
const unchangedWindow = ` WHERE source = $1 AND window_start = $2 AND generation = $3`

// stamp runs one retention write of w, q ending in unchangedWindow and what
// else has to hold. A window it does not find changed since it was read.
func (s *Store) stamp(ctx context.Context, q string, w Window) error {
	res, err := s.db.ExecContext(ctx, q, w.Source, w.Start.UTC(), w.Generation)
	if err != nil {
		return fmt.Errorf("recording webhook retention: %w", err)
	}
	if err := oneRow(res); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrChanged
		}
		return err
	}
	return nil
}

// windows runs a query returning window rows.
func (s *Store) windows(ctx context.Context, q string, args ...any) ([]Window, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("reading webhook windows: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanWindows(rows, 0)
}
