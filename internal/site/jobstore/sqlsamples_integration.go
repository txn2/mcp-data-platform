//go:build integration

package jobstore

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	sqlrecord.Into(out, "active", func(ctx context.Context, db *sql.DB) error {
		_, err := New(db).ActiveJobs(ctx, "site_1")
		return err
	})
	sqlrecord.Into(out, "unseen", func(ctx context.Context, db *sql.DB) error {
		_, err := New(db).UnseenJobs(ctx, "site_1")
		return err
	})
	return out
}
