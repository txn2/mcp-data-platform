//go:build integration

package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// #3165 against PostgreSQL: a call asking for more than the connection's
// ceiling runs and says it was capped, and one the ceiling stops names it, on
// every path a statement takes.
func TestStatementCeiling_RealDB(t *testing.T) {
	onTargets(t, func(t *testing.T) {
		tk, _ := newOrdersTarget(t, map[string]any{"statement_timeout": "1s"})
		ctx := context.Background()
		const slow = "SELECT pg_sleep(20)"

		res, err := tk.Execute(ctx, Statement{Connection: "target", SQL: "INSERT INTO orders VALUES (1, 2)", TimeoutSeconds: 600})
		if err != nil || res.TimeoutCappedBy != 1 || res.RowsAffected != 1 {
			t.Fatalf("a capped execute: %+v, %v", res, err)
		}
		res, err = tk.Query(ctx, Statement{Connection: "target", SQL: "SELECT 1"})
		if err != nil || res.TimeoutCappedBy != 0 {
			t.Fatalf("a call naming no timeout: %+v, %v", res, err)
		}

		begin := func() *Tx {
			x, err := tk.Begin(ctx, TxOptions{Connection: "target"})
			if err != nil {
				t.Fatal(err)
			}
			return x
		}
		x := begin()
		res, err = x.Query(ctx, Statement{SQL: "SELECT 1", TimeoutSeconds: 600})
		if err != nil || res.TimeoutCappedBy != 1 {
			t.Fatalf("a capped tx.query: %+v, %v", res, err)
		}
		x.Rollback()

		for name, run := range map[string]func() error{
			"query": func() error {
				_, err := tk.Query(ctx, Statement{Connection: "target", SQL: slow, TimeoutSeconds: 600})
				return err
			},
			"batch": func() error {
				_, err := tk.Batch(ctx, "target", []Statement{{SQL: slow}})
				return err
			},
			"tx.query": func() error {
				x := begin()
				defer x.Rollback()
				_, err := x.Query(ctx, Statement{SQL: slow, TimeoutSeconds: 600})
				return err
			},
			"query_iter": func() error {
				k, err := tk.OpenCursor(ctx, Statement{Connection: "target", SQL: slow}, 0)
				if err != nil {
					return err
				}
				defer k.Close()
				_, _, err = k.Next(ctx)
				return err
			},
		} {
			var failed *FailedError
			if err := run(); !errors.As(err, &failed) || failed.TimeoutCappedBy != 1 ||
				!strings.Contains(err.Error(), "Stopped at 1 second, the longest a statement may run on target.") ||
				!strings.Contains(err.Error(), "statement_timeout") {
				t.Errorf("%s past the ceiling: %v", name, err)
			}
		}
	})
}

// #3164 against PostgreSQL: the tables of one schema, a partition by its name
// alone, and no view, sequence or other schema's table.
func TestMaintainableTables_RealDB(t *testing.T) {
	onTargets(t, func(t *testing.T) {
		tk, _ := newOrdersTarget(t, nil)
		ctx := context.Background()
		for _, sql := range []string{
			"CREATE SCHEMA shop_dev",
			"CREATE TABLE shop_dev.events (id int, day date) PARTITION BY RANGE (day)",
			"CREATE TABLE shop_dev.events_2026 PARTITION OF shop_dev.events FOR VALUES FROM ('2026-01-01') TO ('2027-01-01')",
			`CREATE TABLE shop_dev."Mixed" (id int)`,
			"CREATE VIEW shop_dev.recent AS SELECT * FROM shop_dev.events",
			"CREATE MATERIALIZED VIEW shop_dev.totals AS SELECT count(*) AS n FROM shop_dev.events",
		} {
			execOK(t, tk, Statement{Connection: "target", SQL: sql})
		}
		for _, tc := range []struct{ schema, table, want string }{
			{"shop_dev", "", "Mixed events totals"},
			{"shop_dev", "events_2026", "events_2026"},
			{"shop_dev", "Mixed", "Mixed"},
			{"shop_dev", "mixed", ""},
			{"shop_dev", "recent", ""},
			{"shop_dev", "orders", ""},
			{"public", "orders", "orders"},
		} {
			got, err := tk.MaintainableTables(ctx, "target", tc.schema, tc.table)
			if err != nil || strings.Join(got, " ") != tc.want {
				t.Errorf("%s/%s = %v, %v; want %q", tc.schema, tc.table, got, err, tc.want)
			}
		}
	})
}
