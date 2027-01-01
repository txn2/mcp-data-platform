//go:build integration

package topics

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	c := callerOf(&access.User{UserID: "u1", Email: "ann@example.com"}, "p1", true)
	sqlrecord.Into(out, "list", func(ctx context.Context, db *sql.DB) error {
		_, err := c.read(ctx, db, c.topics().SampleRequest())
		return err
	})
	sqlrecord.Into(out, "row", func(ctx context.Context, db *sql.DB) error {
		_, err := c.rows(ctx, db, "t1")
		return err
	})
	sqlrecord.Into(out, "tags", func(ctx context.Context, db *sql.DB) error {
		_, err := tagsOf(ctx, db, "p1")
		return err
	})
	sqlrecord.Into(out, "counted", func(ctx context.Context, db *sql.DB) error {
		_, _, err := Counted(ctx, db, "p1", "ann@example.com")
		return err
	})
	sqlrecord.Into(out, "everywhere", func(ctx context.Context, db *sql.DB) error {
		_, err := find(ctx, db, "slate sample", mostFound)
		return err
	})
	sqlrecord.Into(out, "work", func(ctx context.Context, db *sql.DB) error {
		_, err := workOf(ctx, db, "t1", "p1")
		return err
	})
	sqlrecord.Into(out, "told", func(ctx context.Context, db *sql.DB) error {
		_, err := New(Config{DB: db}).Told(ctx, &threads.Thread{ID: "t1"}, false)
		return err
	})
	sqlrecord.Into(out, "chosen", func(ctx context.Context, db *sql.DB) error {
		_, err := New(Config{DB: db}).chosen(ctx, "p1")
		return err
	})
	out["link"], out["follow"], out["lock"], out["set"], out["answer"] = linkSQL, followSQL, lockSQL, setSQL, answerSQL
	return out
}
