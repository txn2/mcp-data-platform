// Package indexapi serves the Indexing tab of the Dashboard (#3438): what could
// not be indexed and why, how much of every kind of content search covers, the
// work that is going on, and every run.
//
// Who may ask: every route is behind the administrators' sign-in. An
// administrator reads the names of what is indexed, whoever it belongs to, and
// never its content: of a memory and of a call, which have no name, the first
// words are the name.
package indexapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
)

// Queue is what the platform indexes by meaning.
type Queue interface {
	Kinds() []string
	Counts(ctx context.Context, kind string) (*indexjobs.KindCounts, error)
	Coverage(ctx context.Context, kind string) (*indexjobs.Coverage, error)
}

// Config is what the routes need.
type Config struct {
	DB *sql.DB
	// Queue is nil without an embedding service.
	Queue Queue
	// KeptDays is how long a run that ended is kept, 0 for always.
	KeptDays int
	Service  *Service
	Trail    adminchange.Trail
	Admin    func(*http.Request) string
}

// Thing is an item of the platform.
type Thing struct {
	// Kind is the kind of content and ID the item's id there.
	Kind     string `json:"kind" example:"resources"`
	KindName string `json:"kind_name" example:"Resource"`
	ID       string `json:"id" example:"0b8f6f0e-5f0f-4c39-9d35-7a4c1c9a8a11"`
	// Name is empty for an item that no longer exists.
	Name string `json:"name" example:"Store manual 2026.pdf"`
}

// Failure is an item that could not be indexed.
type Failure struct {
	// Key names the item in a request to try it again.
	Key string `json:"key" example:"resources/0b8f6f0e-5f0f-4c39-9d35-7a4c1c9a8a11"`
	Thing
	Reason     string `json:"reason" example:"too_long"`
	ReasonName string `json:"reason_name" example:"The text is longer than the embedding service accepts"`
	// Error is what the service said.
	Error string `json:"error" example:"embed failed: input length 9120 exceeds the context length of the model"`
	// Tries is how often it was tried since it was last indexed.
	Tries   int       `json:"tries" example:"15"`
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
	// Now is running or pending while it is being indexed again.
	Now string `json:"now,omitempty" example:"running" enums:"running,pending"`
	// NextAt is when the platform tries it again by itself, missing when that
	// is within the next five minutes.
	NextAt *time.Time `json:"next_at,omitempty"`
}

// The filters and sorts that both lists have.
const (
	kindKey = "kind"
	whyKey  = "why"
	atKey   = "at"
)

// What is read of a row j in more than one place.
const (
	kindColumn   = "j.source_kind"
	statusColumn = "j.status"
	lastAtColumn = "j.last_at"
	newestFirst  = "j.id DESC"
)

// failing is every item whose last tries failed, as rows j.
const failing = `(SELECT source_kind, source_id, COUNT(*) AS times, SUM(attempts) AS tries, MAX(id) AS id,
	MIN(COALESCE(completed_at, created_at)) AS first_at, MAX(COALESCE(completed_at, created_at)) AS last_at,
	(ARRAY_AGG(last_error ORDER BY id DESC))[1] AS last_error
	FROM index_jobs WHERE status = 'failed' AND resolved_at IS NULL GROUP BY source_kind, source_id) j
	LEFT JOIN index_jobs o ON o.source_kind = j.source_kind AND o.source_id = j.source_id AND o.status IN ('pending', 'running')`

func failures() listquery.SQL {
	return listquery.SQL{
		From: failing, Reach: sq.Expr("TRUE"),
		Search: func(text string) sq.Sqlizer { return listquery.Contains(text, nameSQL, "j.last_error") },
		Filters: map[string]listquery.Filter{
			whyKey: {Column: reasonSQL}, kindKey: {Column: kindColumn}, atKey: {Time: lastAtColumn},
		},
		Sorts:   map[string]string{atKey: lastAtColumn, "name": "LOWER(" + nameSQL + ")", "tries": "j.tries", kindKey: kindColumn, whyKey: reasonSQL},
		Default: lastAtColumn + " DESC", Tie: newestFirst, Bound: Bound,
	}
}

// Bound is where the lists stop counting.
const Bound = 10_000

// Failures is a page of what could not be indexed.
type Failures struct {
	Items []Failure `json:"items"`
	listquery.Counts
}

// Run is one time something was indexed, or was to be.
type Run struct {
	ID int64 `json:"id" example:"88121"`
	Thing
	// ItemID is the item's id, as id of a failure: the id here is the run's.
	ItemID string `json:"item_id" example:"0b8f6f0e-5f0f-4c39-9d35-7a4c1c9a8a11"`
	// Result is succeeded, running, pending or failed.
	Result     string `json:"result" example:"succeeded" enums:"succeeded,running,pending,failed"`
	ResultName string `json:"result_name" example:"Indexed"`
	// Trigger is write, reconciler or manual_retry, and TriggerName why it ran.
	Trigger     string `json:"trigger" example:"write"`
	TriggerName string `json:"trigger_name" example:"It was saved or changed"`
	Tries       int    `json:"tries" example:"1"`
	Reason      string `json:"reason,omitempty" example:"too_slow"`
	ReasonName  string `json:"reason_name,omitempty" example:"The embedding service did not answer in time"`
	Error       string `json:"error,omitempty"`
	// Parts is how many parts of a long text are done, while it runs.
	Parts int `json:"parts" example:"68"`
	// At is when it ended, began or was asked for, whichever is last.
	At time.Time `json:"at"`
	// NextAt is when a waiting one is tried.
	NextAt *time.Time `json:"next_at,omitempty"`
}

// Runs is a page of runs.
type Runs struct {
	Items []Run `json:"items"`
	listquery.Counts
}

const runAt = "COALESCE(j.completed_at, j.started_at, j.created_at)"

func runs() listquery.SQL {
	return listquery.SQL{
		From: "index_jobs j", Reach: sq.Expr("TRUE"),
		Search: named,
		Filters: map[string]listquery.Filter{
			kindKey: {Column: kindColumn}, "st": {Column: statusColumn}, "by": {Column: "j.trigger_kind"}, whyKey: {Column: reasonSQL}, atKey: {Time: runAt},
			"item": {Match: func(keys []string) (sq.Sqlizer, error) {
				return sq.Eq{"j.source_kind || '/' || j.source_id": keys}, nil
			}},
		},
		Sorts:   map[string]string{atKey: runAt, "tries": "j.attempts", kindKey: kindColumn, "st": statusColumn},
		Default: newestFirst, Tie: newestFirst, Bound: Bound,
	}
}

// Register adds the routes to mux behind auth, the administrators' sign-in.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, c *Config) {
	if c.DB == nil {
		return
	}
	mux.Handle("GET /api/v1/admin/index-jobs/overview", auth(http.HandlerFunc(c.overview)))
	mux.Handle("GET /api/v1/admin/index-jobs/failed/list", auth(http.HandlerFunc(c.failed)))
	mux.Handle("GET /api/v1/admin/index-jobs/runs/list", auth(http.HandlerFunc(c.runs)))
	mux.Handle("GET /api/v1/admin/index-jobs/ended", auth(http.HandlerFunc(c.ended)))
	mux.Handle("POST /api/v1/admin/index-jobs/failed/bulk", auth(http.HandlerFunc(c.bulk)))
}

// failed handles GET /api/v1/admin/index-jobs/failed/list.
//
// @Summary      List what could not be indexed
// @Description  A page of the items whose last tries to index them failed: search finds them only when the words match, not by meaning. q searches the name and what the service said. The total stops at 10,000, and capped says that more match.
// @Tags         System
// @Produce      json
// @Param        q         query  string    false  "Words"
// @Param        f.why     query  []string  false  "too_long, not_saved, unreadable, no_longer, too_slow, unreachable, refused or other"
// @Param        f.kind    query  []string  false  "Kind of content"
// @Param        f.at      query  []string  false  "When it last failed"
// @Param        sort      query  string    false  "at, name, tries, kind or why, with - for the other way (default -at)"
// @Param        page      query  integer   false  "Page, from 1"
// @Param        per_page  query  integer   false  "Items on a page (default 50, at most 200)"
// @Success      200  {object}  Failures
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/index-jobs/failed/list [get]
func (c *Config) failed(w http.ResponseWriter, r *http.Request) {
	of := failures()
	req, err := listquery.Read(r, of.Fields())
	if err != nil {
		listanswer.Failed(w, r, whatFailed, err)
		return
	}
	out := Failures{Items: []Failure{}}
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) { out.Items, err = c.readFailures(ctx, of, req); return err })
	g.Go(func() (err error) { out.Counts, err = of.Count(ctx, c.DB, req); return err })
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, whatFailed, err)
		return
	}
	label(&out.Counts)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

const (
	whatFailed = "what could not be indexed"
	whatRuns   = "the runs"
	whatAll    = "what is indexed"
)

func label(counts *listquery.Counts) {
	for name, of := range map[string]func(string) string{
		whyKey: reasonName, kindKey: kindName, "st": func(v string) string { return results[v] }, "by": func(v string) string { return triggers[v] },
	} {
		values := counts.Filters[name]
		kept := values[:0]
		for _, v := range values {
			if v.Value == "" { // a run that did not fail has no reason
				continue
			}
			v.Label = of(v.Value)
			kept = append(kept, v)
		}
		if values != nil {
			counts.Filters[name] = kept
		}
	}
}

var failureColumns = []string{kindColumn, "j.source_id", nameSQL, reasonSQL, "j.last_error", "j.times", "j.tries", "j.first_at", lastAtColumn, "COALESCE(o.status, '')"}

func (c *Config) readFailures(ctx context.Context, of listquery.SQL, req listquery.Request) ([]Failure, error) {
	q, err := of.Rows(req, failureColumns...)
	if err != nil {
		return nil, fmt.Errorf("listing what failed: %w", err)
	}
	out := []Failure{}
	err = of.Read(ctx, c.DB, q, func(rows *sql.Rows) error {
		var f Failure
		var times int
		if err := rows.Scan(&f.Kind, &f.ID, &f.Name, &f.Reason, &f.Error, &times, &f.Tries, &f.FirstAt, &f.LastAt, &f.Now); err != nil {
			return fmt.Errorf("reading what failed: %w", err)
		}
		f.complete(times)
		out = append(out, f)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing what failed: %w", err)
	}
	return out, nil
}

// runs handles GET /api/v1/admin/index-jobs/runs/list.
//
// @Summary      List every run of the indexing
// @Description  Each time something was indexed, or is to be, newest first. q searches the names of the items. The total stops at 10,000, and capped says that more match. Runs that ended well are kept for some days only.
// @Tags         System
// @Produce      json
// @Param        q         query  string    false  "Words of the name"
// @Param        f.kind    query  []string  false  "Kind of content"
// @Param        f.st      query  []string  false  "succeeded, running, pending or failed"
// @Param        f.by      query  []string  false  "write, reconciler or manual_retry"
// @Param        f.why     query  []string  false  "Why it failed"
// @Param        f.at      query  []string  false  "When"
// @Param        f.item    query  []string  false  "The runs of one item, as key of a failure"
// @Param        sort      query  string    false  "at, tries, kind or st, with - for the other way"
// @Param        page      query  integer   false  "Page, from 1"
// @Param        per_page  query  integer   false  "Runs on a page (default 50, at most 200)"
// @Success      200  {object}  Runs
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/index-jobs/runs/list [get]
func (c *Config) runs(w http.ResponseWriter, r *http.Request) {
	of := runs()
	req, err := listquery.Read(r, of.Fields())
	if err != nil {
		listanswer.Failed(w, r, whatRuns, err)
		return
	}
	out := Runs{Items: []Run{}}
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) {
		q, err := of.Rows(req, runColumns...)
		if err != nil {
			return fmt.Errorf("listing the runs: %w", err)
		}
		out.Items, err = c.readRuns(ctx, of, q)
		return err
	})
	g.Go(func() (err error) { out.Counts, err = of.Count(ctx, c.DB, req); return err })
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, whatRuns, err)
		return
	}
	label(&out.Counts)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

var runColumns = []string{"j.id", kindColumn, "j.source_id", nameSQL, statusColumn, "j.trigger_kind", "j.attempts", reasonSQL, "j.last_error", "j.items_done", runAt, "j.next_run_at"}

func (c *Config) readRuns(ctx context.Context, of listquery.SQL, q sq.SelectBuilder) ([]Run, error) {
	out := []Run{}
	err := of.Read(ctx, c.DB, q, func(rows *sql.Rows) error {
		var one Run
		var next time.Time
		if err := rows.Scan(&one.ID, &one.Kind, &one.ItemID, &one.Name, &one.Result, &one.Trigger, &one.Tries, &one.Reason, &one.Error, &one.Parts, &one.At, &next); err != nil {
			return fmt.Errorf("reading a run: %w", err)
		}
		one.KindName, one.ResultName, one.TriggerName = kindOne(one.Kind), results[one.Result], triggers[one.Trigger]
		one.ReasonName = reasonName(one.Reason)
		if one.Result == runWaiting {
			one.NextAt = &next
		}
		if one.Result == runIndexed { // the error of an earlier try
			one.Reason, one.ReasonName, one.Error = "", "", ""
		}
		out = append(out, one)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing the runs: %w", err)
	}
	return out, nil
}
