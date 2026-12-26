package catalogscan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// request asks for a scan of one connection. Asked for while it is being read,
// it is scanned once more: what changed since is not in the scan under way.
func (s *Store) request(ctx context.Context, c ConnectionName, by string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO catalog_scan_work (connection_kind, connection_name, requested_by) VALUES ($1, $2, $3)
		ON CONFLICT (connection_kind, connection_name) DO UPDATE SET
		    everything = FALSE, requested_by = EXCLUDED.requested_by, requested_at = EXCLUDED.requested_at, started_at = NULL`,
		c.Kind, c.Name, by)
	if err != nil {
		return fmt.Errorf("recording the scan request: %w", err)
	}
	return nil
}

// planAll notes the connections a scan of everything is about to read.
func (s *Store) planAll(ctx context.Context, all []ConnectionName) error {
	kinds, names := make([]string, len(all)), make([]string, len(all))
	for i, c := range all {
		kinds[i], names[i] = c.Kind, c.Name
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO catalog_scan_work (connection_kind, connection_name, everything)
		SELECT DISTINCT k, n, TRUE FROM unnest($1::text[], $2::text[]) AS c(k, n)
		ON CONFLICT (connection_kind, connection_name) DO UPDATE SET everything = TRUE, started_at = NULL`,
		pq.Array(kinds), pq.Array(names))
	if err != nil {
		return fmt.Errorf("recording what the scan reads: %w", err)
	}
	return nil
}

// endAll records the end of a scan of everything.
func (s *Store) endAll(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
		WITH done AS (DELETE FROM catalog_scan_work WHERE everything)
		UPDATE catalog_scan_state SET finished_at = NOW() WHERE id`)
	if err != nil {
		return fmt.Errorf("recording the scan's end: %w", err)
	}
	return nil
}

// take returns the connections to scan and marks them as being scanned. It is
// called under the scan's lock, so a connection that is marked already was
// left by a scan that broke off while reading it, or is no longer there. It is
// dropped: one that takes the process down must not do so at every start.
func (s *Store) take(ctx context.Context) ([]ConnectionName, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH left_over AS (DELETE FROM catalog_scan_work WHERE started_at IS NOT NULL)
		UPDATE catalog_scan_work SET started_at = NOW() WHERE started_at IS NULL
		RETURNING connection_kind, connection_name`)
	if err != nil {
		return nil, fmt.Errorf("reading what to scan: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ConnectionName
	for rows.Next() {
		var c ConnectionName
		if err := rows.Scan(&c.Kind, &c.Name); err != nil {
			return nil, fmt.Errorf("reading what to scan: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what to scan: %w", err)
	}
	return out, nil
}

// RecordStart notes that a connection is being read.
func (s *Store) RecordStart(ctx context.Context, c ConnectionName) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO catalog_scan_work (connection_kind, connection_name, started_at) VALUES ($1, $2, NOW())
		ON CONFLICT (connection_kind, connection_name) DO UPDATE SET started_at = NOW()`, c.Kind, c.Name)
	if err != nil {
		return fmt.Errorf("recording that %s is being scanned: %w", c.Name, err)
	}
	return nil
}

// State is where the scans are.
type State struct {
	// StartedAt and FinishedAt are those of the last scan of everything.
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// NextAt is when the next one is due. One that is due starts within a
	// minute.
	NextAt time.Time `json:"next_at"`
	// Everything is set while a scan of everything runs.
	Everything bool `json:"everything"`
	// Work are the connections that are being scanned or wait for it, and
	// whether each is being read already.
	Work map[ConnectionName]bool `json:"-"`
}

// State reads where the scans are, for the interval between two of them.
func (s *Store) State(ctx context.Context, interval time.Duration) (State, error) {
	out := State{Work: map[ConnectionName]bool{}}
	var started, finished, requested sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT started_at, finished_at, requested_at FROM catalog_scan_state WHERE id`).
		Scan(&started, &finished, &requested)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, fmt.Errorf("reading the last scan: %w", err)
	}
	out.NextAt = time.Now()
	if started.Valid {
		out.StartedAt = &started.Time
		if !requested.Valid || !requested.Time.After(started.Time) {
			out.NextAt = started.Time.Add(interval)
		}
		if finished.Valid && finished.Time.After(started.Time) {
			out.FinishedAt = &finished.Time
		}
	}
	err = s.readWork(ctx, &out)
	return out, err
}

// readWork adds the connections that are being scanned or wait for it.
func (s *Store) readWork(ctx context.Context, out *State) error {
	rows, err := s.db.QueryContext(ctx, `SELECT connection_kind, connection_name, everything, started_at IS NOT NULL FROM catalog_scan_work`)
	if err != nil {
		return fmt.Errorf("reading what is being scanned: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c ConnectionName
		var everything, reading bool
		if err := rows.Scan(&c.Kind, &c.Name, &everything, &reading); err != nil {
			return fmt.Errorf("reading what is being scanned: %w", err)
		}
		out.Work[c] = reading
		out.Everything = out.Everything || everything
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading what is being scanned: %w", err)
	}
	return nil
}
