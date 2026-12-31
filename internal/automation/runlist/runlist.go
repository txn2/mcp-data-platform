// Package runlist serves the runs of all automations and of one (#3401, #3416):
// search, filters, sorting, pages and the number beside each filter value, and
// for administrators how the runs of a time went.
//
// Everyone signed in sees that an automation ran, how it ended and why it
// failed (#1866, #1994). Who asked for a run, how far it says it is, what was
// written when somebody looked at it and the request it waits for are for those
// who read all of the run; a search does not look into them.
package runlist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/runfact"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// Item is one run of the list.
type Item struct {
	ID         string     `json:"id" example:"dpx_7c1e90"`
	Automation Automation `json:"automation"`
	Result     string     `json:"result" example:"failed" enums:"done,failed,refused,not_responding,running,queued,waiting,skipped,stopped,approved,declined,withdrawn,expired"`
	StartedBy  string     `json:"started_by" example:"schedule" enums:"schedule,event,data,watch,integration,portal,tool,approval"`
	Version    int        `json:"version" example:"9"`
	// Environment is the application environment it ran in.
	Environment string     `json:"environment,omitempty" example:"dev"`
	CreatedAt   time.Time  `json:"created_at"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	DurationMS  int64      `json:"duration_ms" example:"41000"`
	// Files is how many files it wrote.
	Files int `json:"files" example:"2"`

	Failure *runfact.Failure `json:"failure,omitempty"`
	// Note is why a run that did not fail did not do its work.
	Note string `json:"note,omitempty" example:"skipped: run dpx_7c1e8f was still running"`
	// WorksAgain is that the automation has worked since this failure, and
	// Attention that it has not and nobody has looked at the failure.
	WorksAgain bool       `json:"works_again,omitempty"`
	Attention  bool       `json:"attention"`
	LookedAt   *time.Time `json:"looked_at,omitempty"`
	LookedBy   string     `json:"looked_by,omitempty" example:"jane@example.com"`
	// Fires is how many planned runs in a row a refused one stands for.
	Fires      int    `json:"fires,omitempty" example:"12"`
	ScheduleID string `json:"schedule_id,omitempty"`
	// ContinuesRunID is the run whose approval started this one.
	ContinuesRunID string `json:"continues_run_id,omitempty"`
	// Stopping is that somebody asked for it to be stopped.
	Stopping bool `json:"stopping,omitempty"`

	// CanOpen is that the caller reads all of the run; Progress and RequestID
	// are set only then. CanChange is that they own the automation or are an
	// administrator.
	CanOpen   bool      `json:"can_open"`
	CanChange bool      `json:"can_change"`
	Progress  *Progress `json:"progress,omitempty"`
	RequestID string    `json:"request_id,omitempty" example:"apr_4c1f"`
}

// Automation is the automation of a run.
type Automation struct {
	ID          string `json:"id" example:"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"`
	Name        string `json:"name" example:"weekly-sales-by-store"`
	DisplayName string `json:"display_name" example:"Weekly sales by store"`
	Owner       string `json:"owner" example:"jane@example.com"`
}

// Progress is how far a run says it is.
type Progress struct {
	Message string `json:"message" example:"receipts"`
	Done    int64  `json:"done,omitempty" example:"1900"`
	Total   int64  `json:"total,omitempty" example:"4200"`
}

// List is a page of runs.
type List struct {
	Items []Item `json:"items"`
	listquery.Counts
	// KeptDays is how many days a run is kept after it ends.
	KeptDays int `json:"kept_days" example:"365"`
	// Figures is how the runs that match went, on the list of one automation.
	Figures *Figures `json:"figures,omitempty"`
}

// Caller is who asks.
type Caller struct {
	Email string
	Admin bool
}

// Deps is what the routes need.
type Deps struct {
	DB *sql.DB
	// Caller is the signed-in person, nil for nobody.
	Caller func(*http.Request) *Caller
	// Keep is how long a finished run is kept.
	Keep time.Duration
}

type api struct{ Deps }

// Mount serves the lists.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("GET /api/v1/portal/scripts/runs/list", wrap(http.HandlerFunc(a.all)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/runs/list", wrap(http.HandlerFunc(a.ofOne)))
}

// all answers a page of the runs of every automation.
//
// @Summary      List runs
// @Description  A page of the runs of all automations, newest first, for the list in the portal. q searches the automation's name, the message of a failure, the result, how it was started and the owner. Filters, each repeatable: f.show (attention: it failed, the automation has not worked since and nobody has looked at it; running; to_approve), f.result (done, failed, refused, not_responding, running, queued, waiting, skipped, stopped, approved, declined, withdrawn, expired), f.automation (an id), f.hide (an id to leave out), f.started_by (schedule, event for a webhook, data, project, watch, integration, portal for by hand, tool for an AI assistant, approval), f.owner (an address), f.handler (the schedule, webhook, data event, project event or watch that started it, by its id), f.when (1h, 24h, 7d, 30d, or days such as 2026-12-01..2026-12-05, in the time zone tz). sort: started, took, result, files, version, owner, name, with - for descending. Everyone signed in sees every run; who asked for it, its progress and its approval request are left out for those who do not read all of it. The error of a run that a watch or an integration started is for administrators only: anyone else has failure.withheld, and a search does not find it. kept_days is how many days a run is kept after it ends.
// @Tags         Scripts
// @Produce      json
// @Param        q         query  string  false  "Search words"
// @Param        sort      query  string  false  "Order, such as -took"
// @Param        tz        query  string  false  "Time zone of the days"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/runs/list [get]
func (a *api) all(w http.ResponseWriter, r *http.Request) { a.answer(w, r, "") }

// ofOne answers a page of one automation's runs.
//
// @Summary      List one automation's runs
// @Description  A page of one automation's runs, newest first, as GET /portal/scripts/runs/list gives them, without the filters automation, hide and owner. figures says of all the runs that match how many there are, how many worked and failed, and the time half of them took or less.
// @Tags         Scripts
// @Produce      json
// @Param        id        path   string  true   "Automation id"
// @Param        q         query  string  false  "Search words"
// @Param        sort      query  string  false  "Order, such as -took"
// @Param        tz        query  string  false  "Time zone of the days"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/runs/list [get]
func (a *api) ofOne(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if uuid.Validate(id) != nil {
		httpjson.WriteError(w, http.StatusNotFound, "script not found")
		return
	}
	a.answer(w, r, id)
}

func (a *api) answer(w http.ResponseWriter, r *http.Request, scriptID string) {
	c := a.Caller(r)
	if c == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	out, err := a.page(r, c, scriptID)
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	if missing(err) {
		httpjson.WriteError(w, http.StatusNotFound, "script not found")
		return
	}
	if err != nil {
		reqlog.Failed(r, "runs: listing failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The runs could not be loaded. Try again.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) page(r *http.Request, c *Caller, scriptID string) (*List, error) {
	l := list(scriptID, c.Admin)
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		return nil, err
	}
	out := &List{KeptDays: int(a.Keep / (24 * time.Hour))}
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) { out.Items, err = rows(ctx, a.DB, l, req, c); return err })
	g.Go(func() (err error) { out.Counts, err = l.Count(ctx, a.DB, req); return err })
	if scriptID != "" {
		g.Go(func() error {
			f, err := figures(ctx, a.DB, l, req)
			out.Figures = &f
			return err
		})
		g.Go(func() error {
			var there int
			return a.DB.QueryRowContext(ctx, `SELECT 1 FROM scripts WHERE id = $1`, scriptID).Scan(&there)
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading a page of runs: %w", err)
	}
	return out, a.label(r.Context(), out.Filters["automation"])
}

// label names the automations of a filter's values.
func (a *api) label(ctx context.Context, values []listquery.Value) error {
	if len(values) == 0 {
		return nil
	}
	ids := make([]string, len(values))
	for i := range values {
		ids[i] = values[i].Value
	}
	named, err := names(ctx, a.DB, ids)
	for i := range values {
		values[i].Label = named[values[i].Value]
	}
	return err
}
