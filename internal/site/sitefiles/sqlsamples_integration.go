//go:build integration

package sitefiles

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	sqlrecord.Into(out, "dates", func(ctx context.Context, db *sql.DB) error {
		w := &sitesvc.Working{Site: &site.Site{ID: "site_1"}, Release: &site.Release{Number: 1}}
		return (&Service{DB: db}).dates(ctx, w, []File{{Path: "index.html"}})
	})
	return out
}
