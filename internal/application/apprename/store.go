package apprename

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
)

// PostgresStore renames applications in the platform's database.
type PostgresStore struct{ db *sql.DB }

// NewStore is the store over db, as the Renamer reads one.
func NewStore(db *sql.DB) Store { return &PostgresStore{db: db} }

// renameStmt renames an application still named from, unless a site holds
// the name: a site and an application both answer on the pages domain, so
// they never share one. The application's unique name refuses another
// application's.
const renameStmt = `
	UPDATE applications SET name = $3, updated_at = NOW()
	 WHERE id = $1 AND name = $2
	   AND NOT EXISTS (SELECT 1 FROM sites WHERE name = $3)`

// holderQuery is what holds a name: an application, a site, or neither.
const holderQuery = `
	SELECT CASE WHEN EXISTS (SELECT 1 FROM applications WHERE name = $1) THEN 'application'
	            WHEN EXISTS (SELECT 1 FROM sites WHERE name = $1) THEN 'site'
	            ELSE '' END`

// pgUniqueViolation is the SQLSTATE of a name another application holds.
const pgUniqueViolation = "23505"

// Rename gives the application named from the name to.
func (s *PostgresStore) Rename(ctx context.Context, id, from, to string) error {
	res, err := s.db.ExecContext(ctx, renameStmt, id, from, to)
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == pgUniqueViolation {
		return application.ErrNameTaken
	}
	if err != nil {
		return fmt.Errorf("renaming the application: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err //nolint:wrapcheck // nil, or the driver's own
	}
	holder, err := s.Holder(ctx, to)
	if err != nil {
		return err
	}
	if holder == "site" {
		return application.ErrNameTaken
	}
	return &appsvc.RefusedError{Msg: fmt.Sprintf("the application is no longer named %s: it was renamed or removed meanwhile; read it again", from)}
}

// Holder is what holds a name.
func (s *PostgresStore) Holder(ctx context.Context, name string) (string, error) {
	var holder string
	if err := s.db.QueryRowContext(ctx, holderQuery, name).Scan(&holder); err != nil {
		return "", fmt.Errorf("reading what holds the name: %w", err)
	}
	return holder, nil
}
