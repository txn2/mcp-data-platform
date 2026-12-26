//go:build integration

package insights

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	for _, of := range []string{Mine, Review} {
		sqlrecord.Into(out, of, func(ctx context.Context, db *sql.DB) error {
			_, _, err := (&Store{DB: db}).rows(ctx, Reader{Email: "ann@example.com"}, of, true)
			return err
		})
	}
	return out
}
