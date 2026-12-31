package accessreq

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Store keeps the requests.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore returns the store over db.
func NewStore(db *sql.DB) *Store { return &Store{db: db, now: time.Now} }

const columns = `r.id, r.target_type, r.target_id, r.environment, r.requester_id, r.requester_email, r.owner_email, r.message, r.wanted,
	r.status, r.permission, r.reason, r.decided_by, r.decided_at, r.share_id, r.created_at, r.expires_at`

func scan(row interface{ Scan(...any) error }, more ...any) (*Request, error) {
	var r Request
	var decided sql.NullTime
	if err := row.Scan(append([]any{
		&r.ID, &r.TargetType, &r.TargetID, &r.Environment, &r.RequesterID, &r.RequesterEmail, &r.OwnerEmail, &r.Message, &r.Wanted,
		&r.Status, &r.Permission, &r.Reason, &r.DecidedBy, &decided, &r.ShareID, &r.CreatedAt, &r.ExpiresAt,
	}, more...)...); err != nil {
		return nil, fmt.Errorf("reading access request: %w", err)
	}
	if decided.Valid {
		r.DecidedAt = &decided.Time
	}
	return &r, nil
}

// one reads a single request, ErrNotFound for none.
func one(row *sql.Row) (*Request, error) {
	r, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// Open records a pending request, or returns the one already pending for the
// requester and item with created false. A requester who has asked
// MaxPerDay times for the item in the last day is refused.
func (s *Store) Open(ctx context.Context, r Request) (*Request, bool, error) {
	before, err := s.Before(ctx, r.TargetType, r.TargetID, r.RequesterID)
	if err != nil {
		return nil, false, err
	}
	if before.Pending != nil {
		return before.Pending, false, nil
	}
	if before.Today >= MaxPerDay {
		return nil, false, ErrTooMany
	}
	// One that ended without an answer still holds the place of the pending
	// one, so it is closed first.
	if _, err := s.db.ExecContext(ctx,
		`UPDATE access_requests SET status = 'expired'
		 WHERE target_type = $1 AND target_id = $2 AND requester_id = $3 AND status = 'pending' AND expires_at <= $4`,
		r.TargetType, r.TargetID, r.RequesterID, s.now()); err != nil {
		return nil, false, fmt.Errorf("closing an unanswered access request: %w", err)
	}
	created, err := one(s.db.QueryRowContext(ctx,
		`INSERT INTO access_requests AS r (id, target_type, target_id, requester_id, requester_email, owner_email, message, wanted, expires_at, environment)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		 ON CONFLICT DO NOTHING
		 RETURNING `+columns,
		r.ID, r.TargetType, r.TargetID, r.RequesterID, r.RequesterEmail, r.OwnerEmail, r.Message, r.Wanted, r.ExpiresAt, r.Environment))
	if errors.Is(err, ErrNotFound) {
		// Another request from the same person landed first.
		existing, perr := s.Pending(ctx, r.TargetType, r.TargetID, r.RequesterID)
		return existing, false, perr
	}
	return created, err == nil, err
}

// Pending reports the live pending request for the requester and item, or
// ErrNotFound.
func (s *Store) Pending(ctx context.Context, targetType, targetID, requesterID string) (*Request, error) {
	return one(s.db.QueryRowContext(ctx,
		`SELECT `+columns+` FROM access_requests r
		 WHERE r.target_type = $1 AND r.target_id = $2 AND r.requester_id = $3 AND r.status = 'pending' AND r.expires_at > $4`,
		targetType, targetID, requesterID, s.now()))
}

// History is what a person asked for one thing before.
type History struct {
	// Pending is the request that waits, Last the newest one that does not.
	Pending, Last *Request
	// Today is how often they asked in the last 24 hours.
	Today int
}

// Before reads what the requester asked for the item before.
func (s *Store) Before(ctx context.Context, targetType, targetID, requesterID string) (History, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+columns+`, count(*) FILTER (WHERE r.created_at > $4) OVER () FROM access_requests r
		 WHERE r.requester_id = $3 AND r.target_type = $1 AND r.target_id = $2 ORDER BY (r.status = 'pending') DESC, r.created_at DESC, r.id LIMIT 2`,
		targetType, targetID, requesterID, s.now().Add(-24*time.Hour))
	if err != nil {
		return History{}, fmt.Errorf("reading earlier access requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out History
	for rows.Next() {
		r, err := scan(rows, &out.Today)
		if err != nil {
			return History{}, fmt.Errorf("reading an earlier access request: %w", err)
		}
		r.reported(s.now())
		switch {
		case r.Status == StatusPending:
			out.Pending = r
		case out.Last == nil:
			out.Last = r
		}
	}
	if err := rows.Err(); err != nil {
		return History{}, fmt.Errorf("reading earlier access requests: %w", err)
	}
	return out, nil
}

// Get returns one request.
func (s *Store) Get(ctx context.Context, id string) (*Request, error) {
	r, err := one(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM access_requests r WHERE r.id = $1`, id))
	if err != nil {
		return nil, err
	}
	r.reported(s.now())
	return r, nil
}

// ListFilter chooses the waiting requests a list holds: those for items Owner
// owns, or with All every one. Owner's own requests are never among them.
type ListFilter struct {
	Owner, OwnerID string
	All            bool
	// Files are the files Owner is asked about: who uploaded one does not say
	// who may give access to it.
	Files []string
	// IDs are requests listed beside those, whoever owns what they are for:
	// the ones somebody handed Owner (#3710).
	IDs                  []string
	TargetType, TargetID string
	// Limit is the most requests listed, 0 for all of them.
	Limit int
}

// items are the names and owners of what the requests are for, one join for
// each type, so a list reads no item on its own. An item deleted since is not
// joined.
const items = ` LEFT JOIN portal_assets a ON r.target_type = 'asset' AND a.id = r.target_id AND a.deleted_at IS NULL
	LEFT JOIN portal_collections c ON r.target_type = 'collection' AND c.id = r.target_id AND c.deleted_at IS NULL
	LEFT JOIN prompts p ON p.id = CASE WHEN r.target_type = 'prompt' THEN r.target_id::uuid END
	LEFT JOIN resources f ON r.target_type = 'resource' AND f.id = r.target_id AND f.deleted_at IS NULL
	LEFT JOIN sites s ON r.target_type = 'site' AND s.id = r.target_id`

// ListForOwner returns the newest live pending requests the filter chooses,
// each with its item's name, and how many there are in all. The owner is the
// item's now: a request follows an item that was given to somebody else.
func (s *Store) ListForOwner(ctx context.Context, f ListFilter) ([]Request, int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+columns+`, COALESCE(a.name, c.name, NULLIF(p.display_name, ''), p.name, f.display_name, s.name, ''),
		   r.target_type NOT IN ('portal', 'section') AND COALESCE(a.id, c.id, p.id::text, f.id, s.id) IS NULL,
		   COALESCE(a.owner_email, c.owner_email, p.owner_email, s.owner_email, r.owner_email), count(*) OVER ()
		 FROM access_requests r`+items+`
		 WHERE r.status = 'pending' AND r.expires_at > $1
		   AND ($2 OR r.id = ANY($9) OR $3 <> '' AND r.target_type NOT IN ('portal', 'section') AND (
		     f.id IS NULL AND lower(COALESCE(a.owner_email, c.owner_email, p.owner_email, s.owner_email, r.owner_email)) = lower($3)
		     OR f.id = ANY($7)))
		   AND ($8 = '' OR r.requester_id <> $8) AND ($3 = '' OR lower(r.requester_email) <> lower($3))
		   AND ($4 = '' OR (r.target_type = $4 AND r.target_id = $5))
		 ORDER BY r.created_at DESC, r.id LIMIT NULLIF($6, 0)`,
		s.now(), f.All, f.Owner, f.TargetType, f.TargetID, f.Limit, pq.StringArray(f.Files), f.OwnerID, pq.StringArray(f.IDs))
	if err != nil {
		return nil, 0, fmt.Errorf("listing access requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out, total := []Request{}, 0
	for rows.Next() {
		var name, owner string
		var gone bool
		r, err := scan(rows, &name, &gone, &owner, &total)
		if err != nil {
			return nil, 0, fmt.Errorf("reading access request: %w", err)
		}
		r.TargetName, r.Gone, r.owner = name, gone, owner
		if r.TargetType == TargetSection {
			r.TargetName = sectionNames[r.TargetID]
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("listing access requests: %w", err)
	}
	return out, total, nil
}

// Change changes one request in a transaction that holds it: change is given
// the request as it is now, and says what it becomes. An error keeps it as it
// was. on is the transaction, for what is written with it.
func (s *Store) Change(ctx context.Context, id string, change func(ctx context.Context, on undo.Execer, r *Request) error) (*Request, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("changing access request: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	r, err := one(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM access_requests r WHERE r.id = $1 FOR UPDATE`, id))
	if err != nil {
		return nil, err
	}
	r.reported(s.now())
	if err := change(ctx, tx, r); err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE access_requests SET status = $2, permission = $3, reason = $4, decided_by = $5, decided_at = $6, share_id = $7 WHERE id = $1`,
		id, r.Status, r.Permission, r.Reason, r.DecidedBy, r.DecidedAt, r.ShareID)
	var taken *pq.Error
	if errors.As(err, &taken) && taken.Code == uniqueViolation {
		// It would wait again, but its sender asked anew meanwhile.
		return nil, undo.ErrChanged
	}
	if err != nil {
		return nil, fmt.Errorf("changing access request: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("changing access request: %w", err)
	}
	return r, nil
}

const uniqueViolation = "23505"
