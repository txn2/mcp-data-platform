//go:build integration

package autopage

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/automation/autolist"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	sqlrecord.Into(out, "files", func(ctx context.Context, db *sql.DB) error {
		au, c := &automation{id: "6f1c1e52-6a3c-4d7e-9a51-1f6d5c1f0a11"}, &autolist.Caller{Email: "ann@example.com"}
		_, err := (&api{Deps{DB: db}}).filesOf(ctx, au, c, filesQuery(au, c).SampleRequest())
		return err
	})
	return out
}
