// Package viewtrash restores the saved views in Trash and removes them for good
// (#3358).
package viewtrash

import (
	"database/sql"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/libraryapi"
)

// Views restores and removes the saved views in Trash.
type Views struct {
	DB *sql.DB
	// IsAdmin is the portal's rule.
	IsAdmin func(*access.User) bool
}

var _ libraryapi.Held = (*Views)(nil)

const (
	restoreViewSQL = `UPDATE portal_views SET deleted_at = NULL, deleted_by = '' WHERE id = $1 AND deleted_at IS NOT NULL AND ($2 OR owner_id = $3)`
	purgeViewSQL   = `WITH gone AS (DELETE FROM portal_views WHERE id = $1 AND deleted_at IS NOT NULL AND ($2 OR owner_id = $3) RETURNING id),
		stars AS (DELETE FROM portal_favorites WHERE target_type = 'view' AND target_id IN (SELECT id FROM gone)),
		opens AS (DELETE FROM portal_opens WHERE target_type = 'view' AND target_id IN (SELECT id FROM gone))
		SELECT COUNT(*) FROM gone`
)

// Restore takes the view out of Trash with its shares.
func (v *Views) Restore(r *http.Request, id string) error {
	user := access.GetUser(r.Context())
	res, err := v.DB.ExecContext(r.Context(), restoreViewSQL, id, v.IsAdmin(user), user.UserID)
	if err != nil {
		return fmt.Errorf("restoring a view: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("restoring a view: %w", err)
	}
	return one(n)
}

// Purge removes the view for good, with its shares and stars.
func (v *Views) Purge(r *http.Request, id string) error {
	user := access.GetUser(r.Context())
	var n int64
	if err := v.DB.QueryRowContext(r.Context(), purgeViewSQL, id, v.IsAdmin(user), user.UserID).Scan(&n); err != nil {
		return fmt.Errorf("removing a view: %w", err)
	}
	return one(n)
}

func one(n int64) error {
	if n == 0 {
		return library.ErrNotDeleted
	}
	return nil
}
