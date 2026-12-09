package appsvc

import (
	"context"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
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

// Counts is how many of each thing an application's status reports (#2950):
// numbers alone, never a part's name or a finding's text.
type Counts struct {
	// Known is false when the status, or where a schema's migrations stand,
	// could not be read in time: a zero then says nothing.
	Known bool `json:"known" example:"true"`
	// Problems are the status's problems, and Blocking the findings that
	// would refuse a release.
	Problems int `json:"problems" example:"1"`
	Blocking int `json:"blocking" example:"0"`
	// Unreleased is the parts with a version newer than the release's.
	Unreleased int `json:"unreleased" example:"2"`
	// Migrations is each environment's pending migrations, in promotion order;
	// empty for an application holding no schema.
	Migrations []PendingMigrations `json:"migrations"`
}

// PendingMigrations is how many migrations one environment has not applied.
// The environment is "" for an application with no environments.
type PendingMigrations struct {
	Environment string `json:"environment" example:"prod"`
	Pending     int    `json:"pending" example:"1"`
}

// Listed is an application in the list, with its counts.
type Listed struct {
	application.Application
	Counts Counts `json:"counts"`
}

// Counts is an application's status as counts.
func (st *Status) Counts() Counts {
	c := Counts{Known: true, Problems: len(st.Problems), Unreleased: len(st.Pending), Migrations: []PendingMigrations{}}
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
		c.Migrations = append(c.Migrations, PendingMigrations{e.Environment, len(e.Pending)})
	}
	if len(st.Schema.Environments) == 0 {
		c.Migrations = append(c.Migrations, PendingMigrations{Pending: len(st.Schema.Pending)})
	}
	return c
}

// List is every application with its counts. One whose status cannot be read
// is listed with counts that are not Known, and holds up nothing else.
func (s *Service) List(ctx context.Context) ([]Listed, error) {
	apps, err := s.Store.List(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's errors are read by identity
	}
	ctx, cancel := context.WithTimeout(ctx, countsLimit)
	defer cancel()
	counts := make([]chan Counts, len(apps))
	slots := make(chan struct{}, countsAtOnce)
	out := make([]Listed, len(apps))
	for i := range apps {
		counts[i] = make(chan Counts, 1)
		go func(id string, got chan<- Counts) {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				got <- s.countsOf(ctx, id)
			case <-ctx.Done():
				got <- unknownCounts()
			}
		}(apps[i].ID, counts[i])
	}
	for i := range apps {
		out[i].Application = apps[i]
		select {
		case out[i].Counts = <-counts[i]:
		case <-ctx.Done():
			out[i].Counts = unknownCounts()
		}
	}
	return out, nil
}

func unknownCounts() Counts { return Counts{Migrations: []PendingMigrations{}} }

// countsOf reads one application's counts within countLimit. A status read
// past it is discarded: what it could not reach would be counted as a problem.
func (s *Service) countsOf(ctx context.Context, id string) Counts {
	ctx, cancel := context.WithTimeout(ctx, countLimit)
	defer cancel()
	st, err := s.StatusOf(ctx, id)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		slog.WarnContext(ctx, "application: reading the counts for the list failed",
			"application", logsan.SanitizeForLog(id), "error", logsan.SanitizeForLog(err.Error()))
		return unknownCounts()
	}
	return st.Counts()
}
