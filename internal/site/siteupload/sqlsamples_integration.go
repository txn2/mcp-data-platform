//go:build integration

package siteupload

import (
	"context"
	"database/sql"
	"time"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	sqlrecord.Into(out, "expire", func(ctx context.Context, db *sql.DB) error { return (&Service{DB: db}).Expire(ctx) })
	sqlrecord.Into(out, "published", func(ctx context.Context, db *sql.DB) error {
		return (&Service{DB: db}).Published(ctx, "site_1", []File{{SHA256: "ab"}}, time.Now())
	})
	sqlrecord.Into(out, "drop", func(ctx context.Context, db *sql.DB) error {
		return (&Service{DB: db}).drop(ctx, "site_1", "ab", expired, []any{kept.Seconds()})
	})
	return out
}
