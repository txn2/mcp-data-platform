//go:build integration

package pages

import (
	"context"
	"database/sql"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	who := Reader{Email: "ann@example.com", Writer: true}
	run := func(name string, one func(ctx context.Context, s *Store) error) {
		sqlrecord.Into(out, name, func(ctx context.Context, db *sql.DB) error {
			err := one(ctx, &Store{DB: db})
			if errors.Is(err, knowledgepage.ErrNotFound) {
				return nil // no page is there to find
			}
			return err
		})
	}
	run("list", func(ctx context.Context, s *Store) error {
		projects, err := linkfilter.ProjectsOf(ctx, project.KindKnowledgePage, columnID)
		if err != nil {
			return err
		}
		l := list(ctx)
		_, err = s.rows(ctx, &narrowed{sql: l, req: l.SampleRequest(), projects: projects})
		return err
	})
	run("read", func(ctx context.Context, s *Store) error {
		_, err := s.read(ctx, who, "p.id = ?", "kp_1")
		return err
	})
	run("trash", func(ctx context.Context, s *Store) error {
		_, err := s.Trash(ctx, deletedList(ctx).SampleRequest())
		return err
	})
	run("versions", func(ctx context.Context, s *Store) error {
		_, _, err := s.Versions(ctx, "kp_1", 1, 0)
		return err
	})
	run("similar", func(ctx context.Context, s *Store) error {
		_, err := s.Similar(ctx, "How we count a sale", "kp_1")
		return err
	})
	return out
}
