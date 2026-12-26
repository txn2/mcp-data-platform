package indexapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
)

// ReasonCount is how many items could not be indexed for one reason.
type ReasonCount struct {
	Reason
	Count int `json:"count" example:"19100"`
	// Again is how many of them are being indexed again.
	Again int `json:"again" example:"0"`
	// Newest are a few of them, the last to fail first. The list has them all.
	Newest []Failure `json:"newest"`
}

// Kind is a kind of content.
type Kind struct {
	Kind string `json:"kind" example:"resources"`
	Name string `json:"name" example:"Resources"`
	// Indexed and Expected count the parts search finds by meaning and those
	// there should be. A kind that keeps no such number has Known false.
	Indexed  int  `json:"indexed" example:"4178"`
	Expected int  `json:"expected" example:"4180"`
	Known    bool `json:"known"`
	Missing  int  `json:"missing" example:"2"`
	// Failed are the items whose last tries failed, and Left those that are
	// being indexed or wait for it.
	Failed int        `json:"failed" example:"2"`
	Left   int        `json:"left" example:"0"`
	LastAt *time.Time `json:"last_at,omitempty"`
}

// Work is what is being indexed.
type Work struct {
	Running int `json:"running" example:"2"`
	Waiting int `json:"waiting" example:"2"`
	// Now are the first few that run, and Retrying those that failed and are
	// tried again before they count as failed.
	Now      []Run `json:"now"`
	Retrying []Run `json:"retrying"`
	// MostTries is how often an item is tried before it counts as failed.
	MostTries int `json:"most_tries" example:"5"`
}

// Overview is the state of the indexing.
type Overview struct {
	Service State `json:"service"`
	// Failed is how many items could not be indexed, and Reasons why, the most
	// frequent first.
	Failed  int           `json:"failed" example:"4"`
	Reasons []ReasonCount `json:"reasons"`
	Kinds   []Kind        `json:"kinds"`
	Work    Work          `json:"work"`
}

const (
	newest = 25
	atOnce = 4
)

// overview handles GET /api/v1/admin/index-jobs/overview.
//
// @Summary      Read how the indexing stands
// @Description  What could not be indexed, by reason, each with its newest 25 items; every kind of content with how much of it search finds by meaning; what is being indexed now; and whether the embedding service answers. The service is asked when it was not heard in the last minute.
// @Tags         System
// @Produce      json
// @Success      200  {object}  Overview
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/index-jobs/overview [get]
func (c *Config) overview(w http.ResponseWriter, r *http.Request) {
	out, err := c.Read(r.Context())
	if err != nil {
		listanswer.Failed(w, r, whatAll, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// Read reads how the indexing stands.
func (c *Config) Read(ctx context.Context) (*Overview, error) {
	out := &Overview{Reasons: []ReasonCount{}, Kinds: []Kind{}, Work: Work{Now: []Run{}, Retrying: []Run{}, MostTries: indexjobs.MaxAttempts}}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.Service, err = c.Service.State(gctx); return err })
	g.Go(func() (err error) { out.Reasons, err = c.reasons(gctx); return err })
	g.Go(func() (err error) { out.Kinds, err = c.kinds(gctx); return err })
	g.Go(func() (err error) { return c.work(gctx, &out.Work) })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading how the indexing stands: %w", err)
	}
	for _, r := range out.Reasons {
		out.Failed += r.Count
	}
	return out, nil
}

// newestSQL is the newest failures of each reason with how many it has.
var newestSQL = `SELECT why, n, again, source_kind, source_id, ` + nameSQL + `, last_error, times, tries, first_at, last_at, status FROM (
		SELECT q.*, COUNT(*) OVER (PARTITION BY why) AS n, COUNT(*) FILTER (WHERE status <> '') OVER (PARTITION BY why) AS again,
			ROW_NUMBER() OVER (PARTITION BY why ORDER BY last_at DESC, id DESC) AS place
		FROM (SELECT j.*, ` + reasonSQL + ` AS why, COALESCE(o.status, '') AS status FROM ` + failing + `) q) j
		WHERE place <= $1 ORDER BY n DESC, why, place`

func (c *Config) reasons(ctx context.Context) ([]ReasonCount, error) {
	rows, err := c.DB.QueryContext(ctx, newestSQL, newest)
	if err != nil {
		return nil, fmt.Errorf("counting what failed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []ReasonCount{}
	for rows.Next() {
		var f Failure
		var n, again, times int
		if err := rows.Scan(&f.Reason, &n, &again, &f.Kind, &f.ID, &f.Name, &f.Error, &times, &f.Tries, &f.FirstAt, &f.LastAt, &f.Now); err != nil {
			return nil, fmt.Errorf("counting what failed: %w", err)
		}
		f.complete(times)
		if len(out) == 0 || out[len(out)-1].Value != f.Reason {
			out = append(out, ReasonCount{Value: f.Reason, Name: f.ReasonName, Count: n, Again: again})
		}
		last := &out[len(out)-1]
		last.Newest = append(last.Newest, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting what failed: %w", err)
	}
	return out, nil
}

// complete adds what follows from what was read. times is how many runs of the
// item failed.
func (f *Failure) complete(times int) {
	f.Key, f.KindName, f.ReasonName = f.Kind+"/"+f.ID, kindOne(f.Kind), reasonName(f.Reason)
	unit := indexjobs.FailedUnit{Occurrences: times, LastFailedAt: f.LastAt}
	if until, waits := unit.ParkedUntil(); waits && f.Now == "" && until.After(time.Now()) {
		f.NextAt = &until
	}
}

func (c *Config) kinds(ctx context.Context) ([]Kind, error) {
	if c.Queue == nil {
		return []Kind{}, nil
	}
	names := c.Queue.Kinds()
	out := make([]Kind, len(names))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(atOnce)
	for i, name := range names {
		g.Go(func() (err error) { out[i], err = c.kind(ctx, name); return err })
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the kinds of content: %w", err)
	}
	slices.SortStableFunc(out, func(a, b Kind) int { return place(a.Kind) - place(b.Kind) })
	return out, nil
}

func (c *Config) kind(ctx context.Context, name string) (Kind, error) {
	one := Kind{Kind: name, Name: kindName(name)}
	counts, err := c.Queue.Counts(ctx, name)
	if err != nil {
		return one, fmt.Errorf("counting the runs of %s: %w", name, err)
	}
	one.Failed, one.Left, one.LastAt = counts.Failed, counts.Pending+counts.Running, counts.LastActivity
	covered, err := c.Queue.Coverage(ctx, name)
	if err != nil {
		return one, fmt.Errorf("counting what is indexed of %s: %w", name, err)
	}
	if covered != nil {
		one.Indexed, one.Expected, one.Known = covered.Indexed, covered.Expected, covered.ExpectedKnown
		if one.Known {
			one.Missing = max(0, one.Expected-one.Indexed)
		}
	}
	return one, nil
}

func (c *Config) work(ctx context.Context, into *Work) error {
	if err := c.DB.QueryRowContext(ctx, `SELECT COUNT(*) FILTER (WHERE status = 'running'), COUNT(*) FILTER (WHERE status = 'pending')
		FROM index_jobs WHERE status IN ('pending', 'running')`).Scan(&into.Running, &into.Waiting); err != nil {
		return fmt.Errorf("counting what is being indexed: %w", err)
	}
	of := runs()
	for _, part := range []struct {
		into         *[]Run
		where, order string
	}{
		{&into.Now, "j.status = 'running'", "j.started_at DESC"},
		{&into.Retrying, "j.status = 'pending' AND j.attempts > 0", "j.next_run_at"},
	} {
		got, err := c.readRuns(ctx, of, psql.Select(runColumns...).From(of.From).Where(part.where).OrderBy(part.order, of.Tie).Limit(atOnce))
		if err != nil {
			return err
		}
		*part.into = got
	}
	return nil
}

// Failed is how many items could not be indexed, for what needs attention.
func Failed(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT (source_kind, source_id)) FROM index_jobs WHERE status = 'failed' AND resolved_at IS NULL`).Scan(&n)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("counting what could not be indexed: %w", err)
	}
	return n, nil
}
