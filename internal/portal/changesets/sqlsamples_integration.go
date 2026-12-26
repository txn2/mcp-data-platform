//go:build integration

package changesets

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	for name, id := range map[string]string{"all": "", "one": "cs_1"} {
		sqlrecord.Into(out, name, func(ctx context.Context, db *sql.DB) error {
			_, err := (&Store{DB: db}).load(ctx, Reader{All: true}, id)
			return err
		})
	}
	return out
}
