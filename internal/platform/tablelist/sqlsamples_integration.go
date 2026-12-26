//go:build integration

package tablelist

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
		s, v := Store{DB: db}, Viewer{Connections: []string{"warehouse"}}
		_, err := s.Read(ctx, v, s.List(v).SampleRequest())
		return err
	})
	return out
}
