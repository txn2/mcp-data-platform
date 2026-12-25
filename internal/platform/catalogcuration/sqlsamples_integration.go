//go:build integration

package catalogcuration

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	reach := Reach{Connections: []string{"trino/warehouse"}}
	sqlrecord.Into(out, "tables", func(ctx context.Context, db *sql.DB) error {
		_, _, err := New(db).Tables(ctx, reach, tablesQuery(reach).SampleRequest())
		return err
	})
	sqlrecord.Into(out, "sameName", func(ctx context.Context, db *sql.DB) error {
		return New(db).markSameNames(ctx, []Table{{Name: "orders"}}, reach)
	})
	sqlrecord.Into(out, "foundColumns", func(ctx context.Context, db *sql.DB) error {
		return New(db).markColumns(ctx, []Table{{Reference: "mcp:dataset:(trino,warehouse,hive.sales.orders)"}}, "order total")
	})
	sqlrecord.Into(out, "columns", func(ctx context.Context, db *sql.DB) error {
		const dataset = "mcp:dataset:(trino,warehouse,hive.sales.orders)"
		_, _, err := New(db).Columns(ctx, dataset, columnsQuery(dataset).SampleRequest())
		return err
	})
	sqlrecord.Into(out, "suggestFacts", func(ctx context.Context, db *sql.DB) error {
		_, err := New(db).Suggestions(ctx, SuggestFacts, reach)
		return err
	})
	sqlrecord.Into(out, "suggestHeadings", func(ctx context.Context, db *sql.DB) error {
		_, err := New(db).Suggestions(ctx, SuggestHeadings, reach)
		return err
	})
	for _, e := range []entry{{kind: catalog.KindDomain, reference: "r"}, {kind: catalog.KindDataProduct, id: "6f1c1e52-6a3c-4d7e-9a51-1f6d5c1f0a11"}} {
		out["uses "+string(e.kind)] = usesQuery(e, reach).Sample("e.reference")
	}
	return out
}
