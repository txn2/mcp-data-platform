package whstore

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"
)

// ViewCutover is which side of a source's view serves each window (#3241):
// windows starting before Before are read from the compacted table, the rest,
// and the windows Raw names, from the raw segments. WrittenAt is when the view
// was last written with it.
type ViewCutover struct {
	Before    time.Time
	Raw       []time.Time
	WrittenAt time.Time
}

// Same reports whether c and o put every window on the same side.
func (c ViewCutover) Same(o ViewCutover) bool {
	return c.Before.Equal(o.Before) && slices.EqualFunc(c.Raw, o.Raw, func(a, b time.Time) bool { return a.Equal(b) })
}

// Names reports whether c reads the window starting at start raw though it
// starts before Before.
func (c ViewCutover) Names(start time.Time) bool {
	return slices.ContainsFunc(c.Raw, func(t time.Time) bool { return t.Equal(start) })
}

// cutoverQuery computes a source's cutover from its live windows, never below
// $2, the cutover its view holds now, so it only moves forward:
//
//   - Before is the start of the earliest window never compacted, every window
//     before it being in the compacted table; with every window compacted, the
//     end of the latest one; with none, $2.
//   - Raw is every window before Before owed a compaction whose raw partition
//     and segments were never released, so the raw side holds every event it
//     has: a window a late segment landed in, read raw with that segment until
//     it is compacted again, and a window that never was. A window whose raw
//     segments were released stays on the compacted side.
const cutoverQuery = `
	WITH live AS (
	     SELECT window_start, window_seconds, generation, compacted_generation, compacted_at,
	            raw_unregistered_at, raw_deleted_at
	       FROM webhook_windows
	      WHERE source = $1 AND expired_at IS NULL AND unregistered_at IS NULL),
	cut AS (
	     SELECT GREATEST($2::timestamptz, COALESCE(
	            (SELECT MIN(window_start) FROM live WHERE compacted_at IS NULL),
	            (SELECT MAX(window_start + make_interval(secs => window_seconds)) FROM live),
	            $2::timestamptz)) AS before_start)
	SELECT cut.before_start,
	       COALESCE((SELECT array_agg(extract(epoch FROM window_start)::bigint ORDER BY window_start)
	                   FROM live
	                  WHERE window_start < cut.before_start
	                    AND generation <> compacted_generation
	                    AND raw_unregistered_at IS NULL
	                    AND raw_deleted_at IS NULL), '{}')
	  FROM cut`

// CutoverSync is what SyncCutover found and did: the stored cutover it found
// (Prev), the one held now (Next), and whether it wrote the view.
type CutoverSync struct {
	Prev, Next ViewCutover
	Wrote      bool
}

// SyncCutover brings a source's view up to the cutover its windows give, while
// holding the source's stored cutover locked, so two replicas never write its
// view at once. write writes the view with the cutover it is given; the cutover
// is stored only once write succeeds, so the stored one is never ahead of the
// view, which is what raw retention reads (RawReleasable). Unless force is set,
// a cutover the view already holds is not written again.
func (s *Store) SyncCutover(ctx context.Context, source string, force bool, write func(ViewCutover) error) (CutoverSync, error) {
	var c CutoverSync
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return c, fmt.Errorf("beginning the view cutover of webhook source %s: %w", source, err)
	}
	defer func() { _ = tx.Rollback() }()
	if c.Prev, err = lockCutover(ctx, tx, source); err != nil {
		return c, err
	}
	if c.Next, err = computeCutover(ctx, tx, source, c.Prev.Before); err != nil {
		return c, err
	}
	if !force && c.Prev.Same(c.Next) {
		c.Next.WrittenAt = c.Prev.WrittenAt
		if err := tx.Commit(); err != nil {
			return c, fmt.Errorf("reading the view cutover of webhook source %s: %w", source, err)
		}
		return c, nil
	}
	if err := write(c.Next); err != nil {
		return c, err
	}
	c.Wrote = true
	if err := tx.QueryRowContext(ctx,
		`UPDATE webhook_view_cutovers
		    SET before_start = $2, raw_windows = ARRAY(SELECT to_timestamp(x) FROM unnest($3::bigint[]) x), written_at = NOW()
		  WHERE source = $1 RETURNING written_at`,
		source, c.Next.Before.UTC(), pq.Int64Array(epochs(c.Next.Raw))).Scan(&c.Next.WrittenAt); err != nil {
		return c, fmt.Errorf("storing the view cutover of webhook source %s: %w", source, err)
	}
	if err := tx.Commit(); err != nil {
		return c, fmt.Errorf("storing the view cutover of webhook source %s: %w", source, err)
	}
	return c, nil
}

// lockCutover reads a source's stored cutover locked for the transaction,
// adding the zero one for a source that has none yet.
func lockCutover(ctx context.Context, tx *sql.Tx, source string) (ViewCutover, error) {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO webhook_view_cutovers (source) VALUES ($1) ON CONFLICT (source) DO NOTHING`, source); err != nil {
		return ViewCutover{}, fmt.Errorf("adding the view cutover of webhook source %s: %w", source, err)
	}
	var (
		c   ViewCutover
		raw pq.Int64Array
	)
	err := tx.QueryRowContext(ctx,
		`SELECT before_start, ARRAY(SELECT extract(epoch FROM w)::bigint FROM unnest(raw_windows) w ORDER BY w), written_at
		   FROM webhook_view_cutovers WHERE source = $1 FOR UPDATE`, source).Scan(&c.Before, &raw, &c.WrittenAt)
	if err != nil {
		return ViewCutover{}, fmt.Errorf("reading the view cutover of webhook source %s: %w", source, err)
	}
	c.Before = utc(c.Before)
	c.Raw = times(raw)
	return c, nil
}

// computeCutover is the cutover source's windows give, never below floor.
func computeCutover(ctx context.Context, tx *sql.Tx, source string, floor time.Time) (ViewCutover, error) {
	var (
		c   ViewCutover
		raw pq.Int64Array
	)
	if err := tx.QueryRowContext(ctx, cutoverQuery, source, floor.UTC()).Scan(&c.Before, &raw); err != nil {
		return ViewCutover{}, fmt.Errorf("computing the view cutover of webhook source %s: %w", source, err)
	}
	c.Before = utc(c.Before)
	c.Raw = times(raw)
	return c, nil
}

// utc is t in UTC, and the zero time for the year-one instant the column
// defaults to.
func utc(t time.Time) time.Time {
	if t.Year() <= 1 {
		return time.Time{}
	}
	return t.UTC()
}

func epochs(ts []time.Time) []int64 {
	out := make([]int64, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.Unix())
	}
	return out
}

func times(secs []int64) []time.Time {
	out := make([]time.Time, 0, len(secs))
	for _, s := range secs {
		out = append(out, time.Unix(s, 0).UTC())
	}
	return out
}
