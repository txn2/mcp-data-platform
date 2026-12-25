//go:build integration

package codeversions

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	au := &automation{id: "6f1c1e52-6a3c-4d7e-9a51-1f6d5c1f0a11", version: 1}
	sqlrecord.Into(out, "versions", func(ctx context.Context, db *sql.DB) error {
		var req listquery.Request
		l := versionsQuery(au, req)
		_, err := (&api{Deps{DB: db}}).page(ctx, au, l, l.SampleRequest())
		return err
	})
	sqlrecord.Into(out, "users", func(ctx context.Context, db *sql.DB) error {
		l := usersQuery(au)
		return (&api{Deps{DB: db}}).users(ctx, au, l, l.SampleRequest(), &Users{})
	})
	return out
}
