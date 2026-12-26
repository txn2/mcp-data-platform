package appdbwatch

import (
	"context"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/appdbhealth"
)

// Day is one day of a connection's samples (#3467): the size at its end, and
// the highest of what a last value would hide.
type Day struct {
	// Date is the day in the reader's time zone.
	Date      string `json:"date" example:"2026-12-22"`
	SizeBytes int64  `json:"size_bytes" example:"5798205850"`
	// IdleInTransaction is the most sessions that held a transaction open at
	// once, and LongestIdleSeconds how long the longest did.
	IdleInTransaction  int64   `json:"idle_in_transaction" example:"2"`
	LongestIdleSeconds float64 `json:"longest_idle_seconds" example:"840"`
	// DeadPercent is the highest share of dead rows a table had, and
	// DeadTable that table.
	DeadPercent float64 `json:"dead_percent" example:"31"`
	DeadTable   string  `json:"dead_table,omitempty" example:"public.sessions"`
	// Connections is the most connections in use at once.
	Connections int64 `json:"connections" example:"84"`
	Samples     int64 `json:"samples" example:"288"`
}

// daysSQL reduces the samples a database answered to one row a day. A sample
// taken while it did not answer holds zeros, and is left out.
const daysSQL = `SELECT to_char(sampled_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day,
	(array_agg((summary->>'size_bytes')::bigint ORDER BY sampled_at DESC))[1],
	max((summary->>'idle_in_transaction')::bigint), max((summary->>'longest_idle_seconds')::float8),
	max((summary->>'max_dead_ratio')::float8) * 100,
	COALESCE((array_agg(summary->>'max_dead_table' ORDER BY (summary->>'max_dead_ratio')::float8 DESC NULLS LAST, sampled_at DESC))[1], ''),
	max((summary->>'connections')::bigint), count(*)
	FROM appdb_health_samples WHERE connection = $1 AND sampled_at >= $2 AND (summary->>'reachable')::boolean
	GROUP BY day ORDER BY day`

// Days is connection's last days, today included, oldest first, each day as
// zone has it. A day without a sample is left out.
func (s *Service) Days(ctx context.Context, connection string, days int, zone *time.Location) ([]Day, error) {
	now := s.d.Now().In(zone)
	from := time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, zone)
	rows, err := s.d.DB.QueryContext(ctx, daysSQL, connection, from, zone.String())
	if err != nil {
		return nil, fmt.Errorf(errReadHistory, err)
	}
	defer func() { _ = rows.Close() }()
	out := []Day{}
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Date, &d.SizeBytes, &d.IdleInTransaction, &d.LongestIdleSeconds, &d.DeadPercent, &d.DeadTable,
			&d.Connections, &d.Samples); err != nil {
			return nil, fmt.Errorf(errReadHistory, err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errReadHistory, err)
	}
	return out, nil
}

// staleIntervals is how many intervals old a comparison may be and still be
// what the report says.
const staleIntervals = 3

// LastDrift is what connection's newest sample found of its structure, nil
// when no recent sample answered.
func (s *Service) LastDrift(ctx context.Context, connection string, every time.Duration) (*appdbhealth.DriftState, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT connection, sampled_at, summary FROM appdb_health_samples
		WHERE connection = $1 AND sampled_at > $2 ORDER BY sampled_at DESC LIMIT 1`, connection, s.d.Now().UTC().Add(-staleIntervals*every))
	if err != nil {
		return nil, fmt.Errorf(errReadHistory, err)
	}
	points, err := scanPoints(rows)
	if err != nil || len(points) == 0 || !points[0].Sample.Reachable {
		return nil, err
	}
	out := &appdbhealth.DriftState{CheckedAt: points[0].SampledAt, Differences: points[0].Sample.DriftObjects, Schemas: []string{}, Unchecked: []string{}}
	for _, d := range points[0].Sample.Drift {
		switch {
		case !d.Checked:
			out.Unchecked = append(out.Unchecked, d.Schema)
		case len(d.Differences) > 0:
			out.Schemas = append(out.Schemas, d.Schema)
		}
	}
	return out, nil
}
