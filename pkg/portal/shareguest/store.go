package shareguest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Link is one issued one-time link. Only the token's SHA-256 is stored; the
// plaintext exists solely in the emailed URL.
type Link struct {
	ID        string
	ShareID   string
	TokenHash string
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    *time.Time
}

// LinkStore persists one-time links and enforces their single use.
type LinkStore interface {
	// Issue records a freshly issued link, unless most links were asked for
	// its share after since: ok is false then. before is how many were. Of
	// requests at the same time no more than most are recorded.
	Issue(ctx context.Context, l Link, since time.Time, most int) (before int, ok bool, err error)
	// Claim atomically marks the link with tokenHash used, provided it belongs
	// to shareID, is unused, and is unexpired at now. ok reports whether the
	// claim won; a second claim of the same token loses.
	Claim(ctx context.Context, tokenHash, shareID string, now time.Time) (ok bool, err error)
	// AskedSince returns when links were asked for shareID after since, oldest
	// first, which says when the next can be asked for.
	AskedSince(ctx context.Context, shareID string, since time.Time) ([]time.Time, error)
}

// PostgresLinkStore implements LinkStore on portal_share_guest_links.
type PostgresLinkStore struct {
	db *sql.DB
}

// NewPostgresLinkStore creates the production link store.
func NewPostgresLinkStore(db *sql.DB) *PostgresLinkStore {
	return &PostgresLinkStore{db: db}
}

// purgeAge is how long past expiry a link row is kept before Issue sweeps
// it. The margin keeps recent rows visible to the per-share issue cap
// (linkCapWindow) while bounding the table: without the sweep every request
// would add a row forever.
const purgeAge = 24 * time.Hour

// Issue counts and records under a lock on the share, first sweeping rows long
// past their expiry so the table stays bounded by recent activity.
func (s *PostgresLinkStore) Issue(ctx context.Context, l Link, since time.Time, most int) (before int, ok bool, err error) {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM portal_share_guest_links WHERE expires_at < $1`,
		l.CreatedAt.Add(-purgeAge)); err != nil {
		return 0, false, fmt.Errorf("purging expired share guest links: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, fmt.Errorf("beginning a share guest link: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM portal_shares WHERE id = $1 FOR UPDATE`, l.ShareID); err != nil {
		return 0, false, fmt.Errorf("locking the share of a guest link: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM portal_share_guest_links WHERE share_id = $1 AND created_at > $2`,
		l.ShareID, since).Scan(&before); err != nil {
		return 0, false, fmt.Errorf("counting share guest links: %w", err)
	}
	if before >= most {
		return before, false, nil
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO portal_share_guest_links (id, share_id, token_hash, created_at, expires_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		l.ID, l.ShareID, l.TokenHash, l.CreatedAt, l.ExpiresAt); err != nil {
		return 0, false, fmt.Errorf("inserting share guest link: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, false, fmt.Errorf("saving a share guest link: %w", err)
	}
	return before, true, nil
}

// Claim marks the link used in one atomic statement, so a replayed token
// cannot win twice: the row's used_at is both the check and the write.
func (s *PostgresLinkStore) Claim(ctx context.Context, tokenHash, shareID string, now time.Time) (bool, error) {
	var id string
	err := s.db.QueryRowContext(ctx,
		`UPDATE portal_share_guest_links
		 SET used_at = $3
		 WHERE token_hash = $1 AND share_id = $2 AND used_at IS NULL AND expires_at > $3
		 RETURNING id`,
		tokenHash, shareID, now).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("claiming share guest link: %w", err)
	}
	return true, nil
}

// AskedSince lists when links were asked for inside the cap window.
func (s *PostgresLinkStore) AskedSince(ctx context.Context, shareID string, since time.Time) ([]time.Time, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT created_at FROM portal_share_guest_links
		 WHERE share_id = $1 AND created_at > $2 ORDER BY created_at`,
		shareID, since)
	if err != nil {
		return nil, fmt.Errorf("reading share guest links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var asked []time.Time
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			return nil, fmt.Errorf("reading share guest links: %w", err)
		}
		asked = append(asked, at)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading share guest links: %w", err)
	}
	return asked, nil
}

// Verify interface compliance.
var _ LinkStore = (*PostgresLinkStore)(nil)
