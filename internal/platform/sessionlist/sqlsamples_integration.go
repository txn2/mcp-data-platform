//go:build integration

package sessionlist

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
	"github.com/txn2/mcp-data-platform/internal/toollist"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	s := scope{user: "u1"}
	titles := toollist.Titles{"search": "Two words"}
	read := func(context.Context) toollist.Titles { return titles }
	sqlrecord.Into(out, "sessions", func(ctx context.Context, db *sql.DB) error {
		l := s.sessions(titles)
		_, err := (&api{Deps: Deps{DB: db, Titles: read}}).items(ctx, l, l.SampleRequest())
		return err
	})
	sqlrecord.Into(out, "steps", func(ctx context.Context, db *sql.DB) error {
		l := s.steps("s1", titles)
		_, err := (&api{Deps: Deps{DB: db, Titles: read}}).stepRows(ctx, l, l.SampleRequest())
		return err
	})
	return out
}
