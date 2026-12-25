//go:build integration

package tablefiles

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	for name, c := range map[string]tableregister.Caller{
		"member": {UserID: "u1", Email: "ann@example.com", Persona: "finance"}, "admin": {IsAdmin: true},
	} {
		sqlrecord.Into(out, name, func(ctx context.Context, db *sql.DB) error {
			_, err := Picker{DB: db}.Find(ctx, c, "sales")
			return err
		})
	}
	return out
}
