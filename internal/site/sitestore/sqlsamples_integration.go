//go:build integration

package sitestore

import (
	"context"
	"database/sql"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	sqlrecord.Into(out, "siteAccess", func(ctx context.Context, db *sql.DB) error {
		_, err := New(db).SiteAccess(ctx, "site_1", "prod", "ann@example.com", "finance")
		if errors.Is(err, site.ErrNotFound) {
			return nil // no site is there to find
		}
		return err
	})
	return out
}
