//go:build integration

package secretstore

import (
	"context"
	"database/sql"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	sqlrecord.Into(out, "get", func(ctx context.Context, db *sql.DB) error {
		_, err := NewStore(db, nil).Get(ctx, "a")
		if errors.Is(err, ErrNotFound) {
			return nil // no secret is there to find
		}
		return err
	})
	return out
}
