// Package closeddays keeps up to which day a logbook is closed on a project
// (#3737), and the lock that a close and the entries that are being saved take.
//
// A close covers everything below its project, and what is closed for an entry is
// worked out on read: the latest day of its project and of those above it counts.
// Who may close is the caller's to check.
package closeddays

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"
)

// Close is what closes a logbook on a project.
type Close struct {
	// UpTo is the last day that is closed.
	UpTo, By string
	At       time.Time
	// Above is set for a close of a project above it.
	Above bool
}

// Closes are by project and then by the logbook's id.
type Closes map[string]map[string]Close

// closedSQL is what closes each logbook on the projects in $1: the latest day of the
// project's own close and those of the projects above it. A project above that
// nobody who asks can open closes it as well.
const closedSQL = `
	WITH RECURSIVE up(project_id, id, parent_id, depth) AS (
	    SELECT p.id, p.id, p.parent_id, 0 FROM projects p WHERE p.id = ANY($1)
	    UNION ALL
	    SELECT up.project_id, p.id, p.parent_id, up.depth + 1 FROM projects p JOIN up ON p.id = up.parent_id WHERE up.depth < 16)
	SELECT DISTINCT ON (up.project_id, c.log_id) up.project_id, c.log_id, to_char(c.up_to, 'YYYY-MM-DD'), c.closed_by, c.closed_at, up.depth > 0
	  FROM up JOIN project_log_closed c ON c.project_id = up.id
	 ORDER BY up.project_id, c.log_id, c.up_to DESC, up.depth`

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Of reads what is closed on some projects.
func Of(ctx context.Context, db querier, projects []string) (Closes, error) {
	out := Closes{}
	rows, err := db.QueryContext(ctx, closedSQL, pq.Array(projects))
	if err != nil {
		return nil, fmt.Errorf("read the days that are closed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var in, log string
		var c Close
		if err := rows.Scan(&in, &log, &c.UpTo, &c.By, &c.At, &c.Above); err != nil {
			return nil, fmt.Errorf("read a day that is closed: %w", err)
		}
		if out[in] == nil {
			out[in] = map[string]Close{}
		}
		out[in][log] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the days that are closed: %w", err)
	}
	return out, nil
}

// Covers is what closes a day of a logbook on a project, nil for an open day.
func (c Closes) Covers(in, log, day string) *Close {
	if of, ok := c[in][log]; ok && day <= of.UpTo {
		return &of
	}
	return nil
}

// Hold keeps what is closed of some logbooks as it is until tx ends: a close
// waits for the entries that are being saved, and an entry for the close. Every
// statement after it reads what is closed as it stays.
func Hold(ctx context.Context, tx *sql.Tx, logs ...string) error {
	slices.Sort(logs)
	for _, id := range slices.Compact(logs) {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared(hashtextextended('log_closed:' || $1, 0))`, id); err != nil {
			return fmt.Errorf("hold the days that are closed: %w", err)
		}
	}
	return nil
}

// HoldToChange makes a close or an opening of a logbook wait for the entries of it
// that are being saved, and for the changes of which project is below which.
func HoldToChange(ctx context.Context, tx *sql.Tx, log string) error {
	// The project tree comes before every other lock: worklock says the order.
	for _, lock := range []string{"project_tree", "log_closed:" + log} {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lock); err != nil {
			return fmt.Errorf("hold the days that are closed: %w", err)
		}
	}
	return nil
}

// Set closes a logbook on a project up to the day of c, by whom it says.
func Set(ctx context.Context, tx *sql.Tx, in, log string, c Close) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO project_log_closed (project_id, log_id, up_to, closed_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (project_id, log_id) DO UPDATE SET up_to = EXCLUDED.up_to, closed_by = EXCLUDED.closed_by, closed_at = NOW()`,
		in, log, c.UpTo, c.By); err != nil {
		return fmt.Errorf("close the days of a logbook: %w", err)
	}
	return nil
}

// Clear takes a project's own close of a logbook away, and answers up to which day
// it was, "" when there was none.
func Clear(ctx context.Context, tx *sql.Tx, in, log string) (was string, err error) {
	err = tx.QueryRowContext(ctx, `
		DELETE FROM project_log_closed WHERE project_id = $1 AND log_id = $2 RETURNING to_char(up_to, 'YYYY-MM-DD')`, in, log).Scan(&was)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("open the days of a logbook: %w", err)
	}
	return was, nil
}
