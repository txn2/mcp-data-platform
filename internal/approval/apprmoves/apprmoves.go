// Package apprmoves is the approved requests for moves of an application's
// releases (#2968): which were not used yet, and the use of one by the move it
// was given for (#3753).
package apprmoves

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// Approved is an approved request for one move of an application's release
// that nobody has used yet.
type Approved struct {
	ID    string
	Stamp string
	// Release is the one it is for, 0 for a request filed before it was kept.
	Release int
	By      string
	At      time.Time
}

// ErrUsed is an approval of a move that is used already, or is none any more.
var ErrUsed = errors.New("the approval was used already; ask for a new one")

// Store reads the approvals of moves in the platform's database.
type Store struct{ DB *sql.DB }

// Unused is the approved moves into an application's environment that were not
// used, the latest decision first. A failure to read is logged and reads as
// none, which moves nothing.
func (s Store) Unused(ctx context.Context, applicationID, environment string) []Approved {
	out, err := s.readUnused(ctx, applicationID, environment)
	if err != nil {
		slog.WarnContext(ctx, "approvals: reading the approved moves of an application failed", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return out
}

func (s Store) readUnused(ctx context.Context, applicationID, environment string) ([]Approved, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, source_sha256, version, decided_by, decided_at FROM approval_requests
		 WHERE purpose = 'application_release' AND application_id = $1 AND target = $2
		   AND status = 'approved' AND calls_used = 0 ORDER BY decided_at DESC, id`, applicationID, environment)
	if err != nil {
		return nil, fmt.Errorf("reading the approved moves: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Approved
	for rows.Next() {
		var m Approved
		if err := rows.Scan(&m.ID, &m.Stamp, &m.Release, &m.By, &m.At); err != nil {
			return nil, fmt.Errorf("reading an approved move: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the approved moves: %w", err)
	}
	return out, nil
}

// Use counts an approved request as used in tx, the transaction that makes the
// move, so that only one move commits with it. ErrUsed when it was used or is
// approved no more.
func (Store) Use(ctx context.Context, tx *sql.Tx, id string) error {
	res, err := tx.ExecContext(ctx, `
		UPDATE approval_requests SET calls_approved = 1, calls_used = 1
		 WHERE id = $1 AND purpose = 'application_release' AND status = 'approved' AND calls_used = 0`, id)
	if err != nil {
		return fmt.Errorf("using an approval: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("using an approval: %w", err)
	}
	if n != 1 {
		return ErrUsed
	}
	return nil
}
