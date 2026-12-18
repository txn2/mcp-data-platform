package regcatalog

import (
	"context"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
)

// RegistrationsByName is the read DescribedSource needs from the
// registration store.
type RegistrationsByName interface {
	ByName(ctx context.Context, connection, catalog, schema, table string) (*tableregister.Registration, error)
}

// DescribedSource is the lookup trino_describe_table names a registered
// table's file with (#3140): the reference of the resource or asset a
// registration reads, "" for a table no registration made, a webhook
// source's table, or a lookup that failed.
func DescribedSource(store RegistrationsByName) func(ctx context.Context, connection, catalog, schema, table string) string {
	return func(ctx context.Context, connection, catalog, schema, table string) string {
		reg, err := store.ByName(ctx, connection, catalog, schema, table)
		if err != nil {
			slog.DebugContext(ctx, "describe: registration lookup failed", "error", logsan.SanitizeForLog(err.Error()))
			return ""
		}
		if reg == nil {
			return ""
		}
		return sourceRef(*reg)
	}
}
