//go:build integration

package sitehistory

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
		who := Reader{Environments: []string{"prod"}}
		_, err := (&Store{DB: db}).List(ctx, "site_1", who, list("site_1", who).SampleRequest())
		return err
	})
	return out
}
