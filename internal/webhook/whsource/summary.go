package whsource

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// Summary is what a project shows of a source it links (#2996): its name,
// input, whether it is on, how it is doing, and nothing it authenticates
// with. It is read without the auth column, so no secret is selected,
// decrypted or held to answer it.
type Summary struct {
	Name    string `json:"name"`
	Input   string `json:"input"`
	Enabled bool   `json:"enabled"`
	// Persona is the persona whose library the source's files are written
	// to, "" for the administrator library.
	Persona string `json:"-"`
	// EveryMinutes is the length of time one of its files holds.
	EveryMinutes int `json:"-"`
	// EventsLastDay is the requests the source accepted in the last 24
	// hours; LastEventAt when it last wrote events, nil before its first.
	EventsLastDay int64      `json:"events_last_day"`
	LastEventAt   *time.Time `json:"last_event_at"`
	// Failing counts windows whose last compaction failed.
	Failing int `json:"failing"`
}

// The health a summary reads as.
const (
	HealthDisabled = "disabled"
	HealthFailing  = "failing"
	HealthWaiting  = "waiting"
	HealthHealthy  = "healthy"
)

// Health is how the source is doing in one word: off, failing to compact,
// waiting for its first event, or healthy.
func (s Summary) Health() string {
	switch {
	case !s.Enabled:
		return HealthDisabled
	case s.Failing > 0:
		return HealthFailing
	case s.LastEventAt == nil:
		return HealthWaiting
	}
	return HealthHealthy
}

// summaryQuery reads each named source's summary. It never names the auth
// column; config is read for its input, its persona and the time a file holds.
const summaryQuery = `
SELECT s.name, s.enabled, COALESCE(s.config->>'input', ''), COALESCE(s.config->>'persona', ''), COALESCE((s.config->>'compact_every_minutes')::int, 0),
       COALESCE((SELECT SUM(c.count) FROM webhook_request_counts c
                  WHERE c.source = s.name AND c.minute >= $2 AND c.outcome = 'accepted'), 0)::bigint,
       (SELECT MAX(w.last_segment_at) FROM webhook_windows w
         WHERE w.source = s.name AND w.expired_at IS NULL),
       (SELECT COUNT(*) FROM webhook_windows w
         WHERE w.source = s.name AND w.expired_at IS NULL
           AND w.generation <> w.compacted_generation AND w.last_error <> '')::int
  FROM webhook_sources s
 WHERE s.name = ANY($1) OR $3
 ORDER BY s.name`

// Summaries is the summary of each source named, by name; a name no source
// has is absent.
func (s *Store) Summaries(ctx context.Context, names []string, now time.Time) (map[string]Summary, error) {
	list, err := s.readSummaries(ctx, names, false, now)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Summary, len(list))
	for _, sum := range list {
		out[sum.Name] = sum
	}
	return out, nil
}

// AllSummaries is every source's summary, in name order: what an
// administrator picks a source to link from.
func (s *Store) AllSummaries(ctx context.Context, now time.Time) ([]Summary, error) {
	return s.readSummaries(ctx, nil, true, now)
}

// readSummaries reads the summaries of the sources named, or of every source.
func (s *Store) readSummaries(ctx context.Context, names []string, all bool, now time.Time) ([]Summary, error) {
	if names == nil {
		names = []string{}
	}
	rows, err := s.db.QueryContext(ctx, summaryQuery, pq.StringArray(names), now.Add(-24*time.Hour).UTC(), all)
	if err != nil {
		return nil, fmt.Errorf("reading webhook source summaries: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Summary{}
	for rows.Next() {
		var sum Summary
		var last sql.NullTime
		if err := rows.Scan(&sum.Name, &sum.Enabled, &sum.Input, &sum.Persona, &sum.EveryMinutes, &sum.EventsLastDay, &last, &sum.Failing); err != nil {
			return nil, fmt.Errorf("reading webhook source summary: %w", err)
		}
		if sum.Input == "" {
			sum.Input = InputHTTP
		}
		if sum.EveryMinutes <= 0 {
			sum.EveryMinutes = DefaultCompactEveryMinutes
		}
		if last.Valid {
			t := last.Time
			sum.LastEventAt = &t
		}
		out = append(out, sum)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading webhook source summaries: %w", err)
	}
	return out, nil
}
