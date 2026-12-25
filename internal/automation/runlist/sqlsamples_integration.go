//go:build integration

package runlist

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	l, c := list("6f1c1e52-6a3c-4d7e-9a51-1f6d5c1f0a11", false), &Caller{Email: "ann@example.com"}
	req := l.SampleRequest()
	req.Filters["handler"] = []string{"6f1c1e52-6a3c-4d7e-9a51-1f6d5c1f0a11"}
	sqlrecord.Into(out, "rows", func(ctx context.Context, db *sql.DB) error {
		_, err := rows(ctx, db, l, req, c)
		return err
	})
	sqlrecord.Into(out, "figures", func(ctx context.Context, db *sql.DB) error {
		_, err := figures(ctx, db, l, req)
		return err
	})
	return out
}
