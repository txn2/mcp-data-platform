//go:build integration

package tablefiles

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	member := tableregister.Caller{UserID: "u1", Email: "ann@example.com", Persona: "finance"}
	for name, c := range map[string]tableregister.Caller{"member": member, "admin": {IsAdmin: true}} {
		sqlrecord.Into(out, name, func(ctx context.Context, db *sql.DB) error {
			_, err := Picker{DB: db}.Find(ctx, c, "sales")
			return err
		})
	}
	// An administrator opens every file, so no statement asks for them.
	for _, kind := range []string{tableregister.KindResource, tableregister.KindAsset} {
		sqlrecord.Into(out, "member opens "+kind, func(ctx context.Context, db *sql.DB) error {
			return Picker{DB: db}.MarkOpen(ctx, member, []*tablelist.Source{{Kind: kind, ID: "a"}})
		})
	}
	return out
}
