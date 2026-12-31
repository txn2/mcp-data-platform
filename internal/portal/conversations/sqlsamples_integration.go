//go:build integration

package conversations

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	c := caller{reach: portaldomain.NewReach("u1", "ann@example.com", "finance", portaldomain.Scope("")), email: "ann@example.com"}
	sqlrecord.Into(out, "recent", func(ctx context.Context, db *sql.DB) error {
		l := c.recent(ctx)
		_, err := c.read(ctx, db, l, l.SampleRequest())
		return err
	})
	sqlrecord.Into(out, "general", func(ctx context.Context, db *sql.DB) error {
		l := c.general()
		_, err := c.read(ctx, db, l, l.SampleRequest())
		return err
	})
	sqlrecord.Into(out, "about", func(ctx context.Context, db *sql.DB) error {
		l := c.about("kp1")
		_, err := c.read(ctx, db, l, l.SampleRequest())
		return err
	})
	sqlrecord.Into(out, "details", func(ctx context.Context, db *sql.DB) error {
		_, err := c.details(ctx, db, []string{"t1"})
		return err
	})
	sqlrecord.Into(out, "signOffs", func(ctx context.Context, db *sql.DB) error {
		_, err := c.signOffs(ctx, db, []string{"t1"})
		return err
	})
	sqlrecord.Into(out, "messages", func(ctx context.Context, db *sql.DB) error {
		_, err := (&API{DB: db}).messages(ctx, []waiting.Entry{{Message: "e1"}})
		return err
	})
	out["byMessage"] = byMessage
	sqlrecord.Into(out, "naming", func(ctx context.Context, db *sql.DB) error {
		_, err := c.naming(portalperm.WithAccess(ctx, persona.PortalAccess{Knowledge: persona.PortalRead}), db)
		return err
	})
	return out
}
