// Package servedsource checks a promotion against the environment its release
// comes from, in the transaction that makes the move (#3584).
package servedsource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// Check refuses a promotion of a release that its source does not serve any
// more, and keeps the source as it is until tx is done. A move that does
// not say what was looked at is not checked.
func Check(ctx context.Context, tx *sql.Tx, p site.Pointer) error {
	if p.Looked == 0 {
		return nil
	}
	var now site.Release
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(release_number, 0) FROM site_environments
		WHERE site_id = $1 AND name = $2 FOR SHARE`, p.SiteID, p.From).Scan(&now.Number)
	if errors.Is(err, sql.ErrNoRows) {
		return site.ErrNoEnvironment
	}
	if err != nil {
		return fmt.Errorf("lock the environment a release comes from: %w", err)
	}
	if now.Number == p.Looked {
		return nil
	}
	// Read on its own: a joined row would be the one from before the lock.
	err = tx.QueryRowContext(ctx, `SELECT created_by, created_at FROM site_releases WHERE site_id = $1 AND number = $2`, p.SiteID, now.Number).
		Scan(&now.CreatedBy, &now.CreatedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read who made a release: %w", err)
	}
	return site.NotServed(p.Environment, p.From, p.Looked, now)
}
