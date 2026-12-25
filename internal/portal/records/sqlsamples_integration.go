//go:build integration

package records

import (
	"context"
	"database/sql"
	"fmt"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	for _, whole := range []bool{false, true} {
		sqlrecord.Into(out, fmt.Sprintf("whole=%t", whole), func(ctx context.Context, db *sql.DB) error {
			_, err := Read(ctx, sharedtx.Over(db), sq.Eq{columnID: []string{"a"}}, whole, whole)
			return err
		})
	}
	return out
}
