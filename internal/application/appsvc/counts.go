package appsvc

import (
	"context"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/applisting"
)

// Counts is an application's status as counts.
func (st *Status) Counts() applisting.Counts {
	c := applisting.Counts{Known: true, Problems: len(st.Problems), Unreleased: len(st.Pending), Migrations: []applisting.PendingMigrations{}}
	for _, f := range st.Findings {
		if f.Blocks {
			c.Blocking++
		}
	}
	if st.Schema == nil {
		return c
	}
	c.Known = st.Schema.Problem == ""
	for _, e := range st.Schema.Environments {
		c.Known = c.Known && e.Problem == ""
		c.Migrations = append(c.Migrations, applisting.PendingMigrations{Environment: e.Environment, Pending: len(e.Pending)})
	}
	if len(st.Schema.Environments) == 0 {
		c.Migrations = append(c.Migrations, applisting.PendingMigrations{Pending: len(st.Schema.Pending)})
	}
	return c
}

// List is every application with its counts, as Board answers them.
func (s *Service) List(ctx context.Context) ([]applisting.Listed, error) {
	apps, err := s.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	return s.Counted(ctx, apps, 0), nil
}

// Page is limit applications by name from offset on, each with its counts,
// and how many there are in all. Only the page's applications are counted.
func (s *Service) Page(ctx context.Context, limit, offset int) (page []applisting.Listed, total int, err error) {
	apps, total, err := s.Store.Page(ctx, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	return s.Counted(ctx, apps, 0), total, nil
}

// Counted is apps as a list shows them, with counts no older than maxAge
// unless an application is too slow to wait for (#3583).
func (s *Service) Counted(ctx context.Context, apps []application.Application, maxAge time.Duration) []applisting.Listed {
	s.counting.Do(func() {
		s.board = applisting.NewBoard(func(ctx context.Context, id string) (applisting.Counts, error) {
			st, err := s.StatusOf(ctx, id)
			if err != nil {
				return applisting.Unknown(), err
			}
			return st.Counts(), nil
		}, s.Counts)
	})
	ids := make([]string, len(apps))
	for i := range apps {
		ids[i] = apps[i].ID
	}
	counts := s.board.Of(ctx, ids, maxAge)
	out := make([]applisting.Listed, len(apps))
	for i := range apps {
		out[i] = applisting.Of(&apps[i]).With(counts[apps[i].ID])
	}
	return out
}
