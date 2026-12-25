package whstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"
)

// Status is what a source's page reports about it.
type Status struct {
	// LastHour and LastDay are request counts by outcome.
	LastHour map[string]int64 `json:"last_hour"`
	LastDay  map[string]int64 `json:"last_day"`
	// LastSegmentAt is when a segment of accepted events was last written,
	// which is when the source last received an event. A sender that stops
	// produces no error on the receiving side; this is how that shows.
	LastSegmentAt *time.Time `json:"last_segment_at"`
	// LastCompactedWindow is the start of the newest window whose Parquet
	// file holds every event its segments do.
	LastCompactedWindow *time.Time `json:"last_compacted_window"`
	// Pending counts windows owed a compaction: not yet compacted, or
	// dirtied by a segment written after they were.
	Pending int `json:"pending"`
	// Failing counts pending windows whose last compaction attempt failed.
	Failing   int    `json:"failing"`
	LastError string `json:"last_error,omitempty"`
	// OldestWindow is the start of the oldest window still held.
	OldestWindow *time.Time `json:"oldest_window"`
	// AckLastHour and AckLastDay are how long the deliveries answered 202
	// waited for that answer.
	AckLastHour AckLatency  `json:"ack_last_hour"`
	AckLastDay  AckLatency  `json:"ack_last_day"`
	Rejections  []Rejection `json:"rejections"`
	// SegmentsOpenWindow and SegmentsPerWindowP95 are the segments recorded
	// against the open window, and the 95th percentile of that count over
	// the windows that started in the last day (#2132), as the overview of
	// every source reports them.
	SegmentsOpenWindow   int64 `json:"segments_open_window"`
	SegmentsPerWindowP95 int64 `json:"segments_per_window_p95"`
}

// Status reads a source's status at now.
func (s *Store) Status(ctx context.Context, source string, now time.Time) (Status, error) {
	st := Status{LastHour: map[string]int64{}, LastDay: map[string]int64{}, Rejections: []Rejection{}}
	if err := s.readCounts(ctx, source, now, &st); err != nil {
		return Status{}, err
	}
	var lastSeg, lastCompacted, oldest sql.NullTime
	var lastError sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT MAX(last_segment_at),
		        MAX(window_start) FILTER (WHERE compacted_at IS NOT NULL AND generation = compacted_generation),
		        COUNT(*) FILTER (WHERE generation <> compacted_generation AND unregistered_at IS NULL),
		        COUNT(*) FILTER (WHERE generation <> compacted_generation AND unregistered_at IS NULL AND last_error <> ''),
		        MIN(window_start),
		        (SELECT last_error FROM webhook_windows e
		          WHERE e.source = $1 AND e.expired_at IS NULL AND e.last_error <> ''
		          ORDER BY e.window_start DESC LIMIT 1),
		        COALESCE(MAX(generation) FILTER (WHERE window_start + make_interval(secs => window_seconds) > $2), 0),
		        COALESCE(CEIL(PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY generation)
		                 FILTER (WHERE window_start >= $3)), 0)::bigint
		   FROM webhook_windows
		  WHERE source = $1 AND expired_at IS NULL`, source, now.UTC(), now.Add(-24*time.Hour).UTC(),
	).Scan(&lastSeg, &lastCompacted, &st.Pending, &st.Failing, &oldest, &lastError,
		&st.SegmentsOpenWindow, &st.SegmentsPerWindowP95); err != nil {
		return Status{}, fmt.Errorf("reading webhook window status: %w", err)
	}
	st.LastSegmentAt = timePtr(lastSeg)
	st.LastCompactedWindow = timePtr(lastCompacted)
	st.OldestWindow = timePtr(oldest)
	st.LastError = lastError.String

	lat, err := s.readLatency(ctx, source, now)
	if err != nil {
		return Status{}, err
	}
	st.AckLastHour, st.AckLastDay = lat[source].hour, lat[source].day

	rows, err := s.db.QueryContext(ctx,
		`SELECT source, first_at, rejected_at, count, outcome, reason, request_hash, event_ids FROM webhook_rejections
		  WHERE source = $1 ORDER BY rejected_at DESC, id DESC`, source)
	if err != nil {
		return Status{}, fmt.Errorf("reading webhook rejections: %w", err)
	}
	st.Rejections, err = scanRejections(rows)
	if err != nil {
		return Status{}, err
	}
	return st, nil
}

// scanRejections reads rows of source, first_at, rejected_at, count, outcome,
// reason, request_hash and event_ids, and closes them.
func scanRejections(rows *sql.Rows) ([]Rejection, error) {
	defer func() { _ = rows.Close() }()
	out := make([]Rejection, 0)
	for rows.Next() {
		var (
			r   Rejection
			ids pq.StringArray
		)
		if err := rows.Scan(&r.Source, &r.FirstAt, &r.At, &r.Count, &r.Outcome, &r.Reason, &r.RequestHash, &ids); err != nil {
			return nil, fmt.Errorf("scanning webhook rejection: %w", err)
		}
		r.FirstAt, r.At = r.FirstAt.UTC(), r.At.UTC()
		r.EventIDs = append(make([]string, 0, len(ids)), ids...)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating webhook rejections: %w", err)
	}
	return out, nil
}

// readCounts fills the last hour's and last day's counts.
func (s *Store) readCounts(ctx context.Context, source string, now time.Time, st *Status) error {
	rows, err := s.db.QueryContext(ctx,
		`SELECT outcome,
		        COALESCE(SUM(count) FILTER (WHERE minute >= $2), 0),
		        SUM(count)
		   FROM webhook_request_counts
		  WHERE source = $1 AND minute >= $3
		  GROUP BY outcome`,
		source, now.Add(-time.Hour).UTC(), now.Add(-24*time.Hour).UTC())
	if err != nil {
		return fmt.Errorf("reading webhook request counts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			outcome   string
			hour, day int64
		)
		if err := rows.Scan(&outcome, &hour, &day); err != nil {
			return fmt.Errorf("scanning webhook request count: %w", err)
		}
		if hour > 0 {
			st.LastHour[outcome] = hour
		}
		st.LastDay[outcome] = day
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterating webhook request counts: %w", err)
	}
	return nil
}

// SourcesForResources returns, for each resource id that holds a compacted
// window, the source the window belongs to.
func (s *Store) SourcesForResources(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT resource_id, source FROM webhook_windows
		  WHERE resource_id = ANY($1::text[]) AND expired_at IS NULL`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading webhook window resources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, source string
		if err := rows.Scan(&id, &source); err != nil {
			return nil, fmt.Errorf("scanning webhook window resource: %w", err)
		}
		out[id] = source
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating webhook window resources: %w", err)
	}
	return out, nil
}

// ResourceIDs returns the resources a source's windows were written as.
func (s *Store) ResourceIDs(ctx context.Context, source string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT resource_id FROM webhook_windows WHERE source = $1 AND resource_id <> ''`, source)
	if err != nil {
		return nil, fmt.Errorf("reading webhook window resources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning webhook window resource: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating webhook window resources: %w", err)
	}
	return out, nil
}

// timePtr returns a nullable time as a pointer in UTC.
func timePtr(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	u := t.Time.UTC()
	return &u
}

// Facts is what the list of sources says of one source (#3490).
type Facts struct {
	Summary
	// Storage is what the source holds.
	Storage SourceStorage
	// Refused is why most of the last day's refused requests were refused,
	// nil when none was.
	Refused *RefusedMost
}

// RefusedMost is the reason most refused requests of a source share.
type RefusedMost struct {
	Outcome string    `json:"outcome" example:"unauthorized"`
	Reason  string    `json:"reason" example:"the signature does not match"`
	Count   int64     `json:"count" example:"142"`
	At      time.Time `json:"at"`
}

// Facts reads the summary, the storage and the most frequent refusal of every
// source, or of source alone when it is not empty, each in one read, at the
// same time. No series and no telemetry is read.
func (s *Store) Facts(ctx context.Context, source string, now time.Time) (map[string]Facts, error) {
	counts, windows := map[string]Summary{}, map[string]Summary{}
	var (
		latency map[string]ackSpans
		stored  []SourceStorage
		refused map[string]RefusedMost
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return s.overviewCounts(gctx, source, now, counts) })
	g.Go(func() error { return s.overviewWindows(gctx, source, now, windows) })
	g.Go(func() (err error) { latency, err = s.readLatency(gctx, source, now); return err })
	g.Go(func() (err error) { stored, err = s.Storage(gctx, source); return err })
	g.Go(func() (err error) { refused, err = s.refusedMost(gctx, source, now.Add(-24*time.Hour)); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the state of the sources: %w", err)
	}
	out := map[string]Facts{}
	for name, sum := range mergeSummaries(counts, windows, latency) {
		out[name] = Facts{Summary: sum}
	}
	at := func(name string) Facts {
		f, ok := out[name]
		if !ok {
			f.Summary = emptySummary()
		}
		return f
	}
	for _, st := range stored {
		f := at(st.Source)
		f.Storage = st
		out[st.Source] = f
	}
	for name, most := range refused {
		f := at(name)
		f.Refused = &most
		out[name] = f
	}
	return out, nil
}

// refusedMost is the most frequent reason among the refusals each source keeps
// from since on.
func (s *Store) refusedMost(ctx context.Context, source string, since time.Time) (map[string]RefusedMost, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT ON (source) source, outcome, reason, n, at FROM (
		    SELECT source, outcome, reason, SUM(count)::bigint AS n, MAX(rejected_at) AS at
		      FROM webhook_rejections
		     WHERE rejected_at >= $1 AND ($2::text = '' OR source = $2::text)
		     GROUP BY source, outcome, reason) reasons
		  ORDER BY source, n DESC, at DESC`, since.UTC(), source)
	if err != nil {
		return nil, fmt.Errorf("reading why webhook requests were refused: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]RefusedMost{}
	for rows.Next() {
		var (
			name string
			most RefusedMost
		)
		if err := rows.Scan(&name, &most.Outcome, &most.Reason, &most.Count, &most.At); err != nil {
			return nil, fmt.Errorf("scanning why webhook requests were refused: %w", err)
		}
		most.At = most.At.UTC()
		out[name] = most
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading why webhook requests were refused: %w", err)
	}
	return out, nil
}

// OutcomeCounts is how many requests had each outcome from from until to, over
// sources, or over every source when none is named. The refusals themselves
// are kept only up to a number for each source and outcome.
func (s *Store) OutcomeCounts(ctx context.Context, sources []string, from, to time.Time) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT outcome, SUM(count)::bigint FROM webhook_request_counts
		  WHERE minute >= $1 AND ($2::timestamptz IS NULL OR minute < $2)
		    AND (cardinality($3::text[]) = 0 OR source = ANY($3::text[]))
		  GROUP BY outcome`, from.UTC(), bound(to), pq.Array(append([]string{}, sources...)))
	if err != nil {
		return nil, fmt.Errorf("counting webhook requests by outcome: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var (
			outcome string
			n       int64
		)
		if err := rows.Scan(&outcome, &n); err != nil {
			return nil, fmt.Errorf("scanning webhook requests by outcome: %w", err)
		}
		out[outcome] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting webhook requests by outcome: %w", err)
	}
	return out, nil
}
