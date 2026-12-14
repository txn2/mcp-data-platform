package appsvc

import (
	"context"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/applisting"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const (
	// countLimit is how long the list waits for one application's counts, and
	// countsLimit for all of them.
	countLimit  = 3 * time.Second
	countsLimit = 8 * time.Second
	// countsAtOnce is how many are read together.
	countsAtOnce = 8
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

// List is every application with its counts. One whose status cannot be read
// is listed with counts that are not Known, and holds up nothing else.
func (s *Service) List(ctx context.Context) ([]applisting.Listed, error) {
	apps, err := s.Store.List(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's errors are read by identity
	}
	return s.counted(ctx, apps), nil
}

// Page is limit applications by name from offset on, each with its counts,
// and how many there are in all. Only the page's applications are counted.
func (s *Service) Page(ctx context.Context, limit, offset int) (page []applisting.Listed, total int, err error) {
	apps, total, err := s.Store.Page(ctx, limit, offset)
	if err != nil {
		return nil, 0, err //nolint:wrapcheck // the store's errors are read by identity
	}
	return s.counted(ctx, apps), total, nil
}

// counted is apps as the list shows them, their counts read together within
// countsLimit.
func (s *Service) counted(ctx context.Context, apps []application.Application) []applisting.Listed {
	ctx, cancel := context.WithTimeout(ctx, countsLimit)
	defer cancel()
	counts := make([]chan applisting.Counts, len(apps))
	slots := make(chan struct{}, countsAtOnce)
	out := make([]applisting.Listed, len(apps))
	for i := range apps {
		counts[i] = make(chan applisting.Counts, 1)
		go func(id string, got chan<- applisting.Counts) {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				got <- s.countsOf(ctx, id)
			case <-ctx.Done():
				got <- applisting.Unknown()
			}
		}(apps[i].ID, counts[i])
	}
	for i := range apps {
		out[i] = applisting.Of(&apps[i])
		select {
		case out[i].Counts = <-counts[i]:
		case <-ctx.Done():
			out[i].Counts = applisting.Unknown()
		}
	}
	return out
}

// countsOf reads one application's counts within countLimit. A status read
// past it is discarded: what it could not reach would be counted as a problem.
func (s *Service) countsOf(ctx context.Context, id string) applisting.Counts {
	ctx, cancel := context.WithTimeout(ctx, countLimit)
	defer cancel()
	st, err := s.StatusOf(ctx, id)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		slog.WarnContext(ctx, "application: reading the counts for the list failed",
			"application", logsan.SanitizeForLog(id), "error", logsan.SanitizeForLog(err.Error()))
		return applisting.Unknown()
	}
	return st.Counts()
}
