//go:build integration

package skipped

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	sqlrecord.Into(out, "list", func(ctx context.Context, db *sql.DB) error {
		_, _, err := New(db).List(ctx, "import_1", list("import_1").SampleRequest())
		return err
	})
	return out
}
