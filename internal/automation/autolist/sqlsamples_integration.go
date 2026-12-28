//go:build integration

package autolist

import (
	"context"
	"database/sql"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	sqlrecord.Into(out, "rows", func(ctx context.Context, db *sql.DB) error {
		projects, err := linkfilter.ProjectsOf(ctx, linkfilter.KindAutomation, "s.id::text")
		if err != nil {
			return err
		}
		s := scope{email: "ann@example.com", projects: projects, attrs: sq.Expr("TRUE"), attentionFirst: true}
		_, err = s.rows(ctx, db, s.list().SampleRequest())
		return err
	})
	return out
}
