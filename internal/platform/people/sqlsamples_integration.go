//go:build integration

package people

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	for name, lock := range map[string]string{"access": "", "accessLocked": " FOR UPDATE"} {
		sqlrecord.Into(out, name, func(ctx context.Context, db *sql.DB) error {
			_, err := readAccess(ctx, db, []string{"ann@example.com"}, lock)
			return err
		})
	}
	return out
}
