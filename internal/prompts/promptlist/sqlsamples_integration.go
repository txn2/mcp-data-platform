//go:build integration

package promptlist

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	sqlrecord.Into(out, "read", func(ctx context.Context, db *sql.DB) error {
		_, err := (&Store{DB: db}).read(ctx, Viewer{UserID: "u1", Email: "ann@example.com"}, "sales", nil)
		return err
	})
	return out
}
