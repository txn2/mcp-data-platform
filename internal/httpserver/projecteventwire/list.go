package projecteventwire

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/runfact"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/projectrun"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
	"github.com/txn2/mcp-data-platform/internal/project/projecthttp"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type api struct {
	Deps
	store *projectrun.Store
	rules *projectrun.Rules
}

func (a *api) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/portal/projects/{id}/handlers", a.Wrap(http.HandlerFunc(a.list)))
}

// Handlers is the body of GET /api/v1/portal/projects/{id}/handlers.
type Handlers struct {
	Handlers []Handler `json:"handlers"`
}

// Handler is an automation that something in the project starts, as everyone on
// the team reads it.
type Handler struct {
	Handler     string               `json:"handler" example:"0197a1f4-5b1e-7c3a-9d2e-3f4a5b6c7d8e"`
	Enabled     bool                 `json:"enabled"`
	Events      []string             `json:"events" example:"state" enums:"created,state,assigned,due,late,moved,archived,attribute,entry,budget,comment,member,linked"`
	OnlyWhen    []happened.Condition `json:"only_when"`
	SubProjects bool                 `json:"sub_projects"`
	Automation  Automation           `json:"automation"`
	Owner       Person               `json:"owner"`
	// Runs is how many of the runs that are kept it started.
	Runs int  `json:"runs" example:"31"`
	Last *Run `json:"last,omitempty"`
	// NotRun is what happened lately and started no run.
	NotRun *projectrun.NotRun `json:"not_run,omitempty"`
	// Stopped is why it starts nothing any more: whoever set it may not have it.
	Stopped string `json:"stopped,omitempty" example:"Marcus Johnson no longer leads this project. A Lead can add it again."`
}

// Automation is what a handler runs.
type Automation struct {
	ID   string `json:"id"`
	Name string `json:"name" example:"Tell the team about blocked work"`
	// CanOpen is whether the reader opens the pages of automations.
	CanOpen bool `json:"can_open"`
}

// Person is whose the automation is.
type Person struct {
	Email string `json:"email" example:"dana@example.com"`
	Name  string `json:"name" example:"Dana Lee"`
}

// Run is the last run it started.
type Run struct {
	ID     string    `json:"id" example:"sr_5d21a7"`
	Status string    `json:"status" enums:"succeeded,failed,running"`
	At     time.Time `json:"at"`
	// Error is why it failed: for who opens automations in the words of the
	// failure, and else what kind of failure it was.
	Error string `json:"error,omitempty" example:"The code stopped at line 12."`
}

// list answers what the project starts.
//
// @Summary      List what starts for what happens in a project
// @Description  The automations that something in the project starts (#3740), for everyone who opens it: the handlers of the project, those of the projects above it that include sub-projects, and those of every project. Each has what it runs for, whose automation it is, how many of the runs that are kept it started, the last one, not_run (what happened and started no run in the last day, and why) and stopped (why it starts nothing any more). A handler of a project the reader does not open leaves out the assignee and the epic it is narrowed to, and why a run failed is said in full only to who opens automations. Added on the automation, with POST /portal/scripts/{id}/handlers.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project ID"
// @Success      200  {object}  Handlers
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/handlers [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	out, err := a.handlers(r.Context(), r.PathValue("id"))
	projecthttp.Answer(w, r, http.StatusOK, out, err)
}

// judgedAtOnce is how many handlers' right is asked at a time.
const judgedAtOnce = 4

func (a *api) handlers(ctx context.Context, id string) (*Handlers, error) {
	who, ok := a.Actor(ctx)
	if !ok || !a.Projects.Opens(ctx, who, id) {
		return nil, project.ErrNotFound
	}
	all, err := a.store.OnProject(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &Handlers{Handlers: make([]Handler, len(all))}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(judgedAtOnce)
	owners := []string{}
	for i := range all {
		owners = append(owners, strings.ToLower(all[i].Owner))
		g.Go(func() (err error) {
			out.Handlers[i], err = a.one(gctx, who, id, &all[i])
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("list what a project starts: %w", err)
	}
	names, err := a.rules.Names(ctx, owners)
	if err != nil {
		return nil, err
	}
	for i := range out.Handlers {
		p := &out.Handlers[i].Owner
		p.Name = names[strings.ToLower(p.Email)]
	}
	return out, nil
}

func (a *api) one(ctx context.Context, who project.Actor, in string, h *projectrun.OnProject) (Handler, error) {
	stopped, err := a.rules.Stopped(ctx, &h.Handler)
	if err != nil {
		return Handler{}, err
	}
	opens := who.Admin || portalperm.Admits(ctx, http.MethodGet, "/api/v1/portal/scripts/list")
	out := Handler{
		Handler: h.ID, Enabled: h.Enabled, Events: h.Events, OnlyWhen: append([]happened.Condition{}, h.OnlyWhen...), SubProjects: h.SubProjects,
		Automation: Automation{ID: h.ScriptID, Name: h.Script, CanOpen: opens}, Owner: Person{Email: h.Owner},
		Runs: h.Runs, Stopped: stopped, NotRun: h.NotRun, Last: last(who.Admin, opens, h.LastRun),
	}
	if out.NotRun != nil && out.NotRun.OfScript() && !opens {
		out.NotRun = &projectrun.NotRun{Count: h.NotRun.Count, At: h.NotRun.At, Reason: "the automation could not start. Its owner can see why"}
	}
	if h.Project != in && !a.opensOther(ctx, who, h.Project) {
		out.OnlyWhen = slices.DeleteFunc(out.OnlyWhen, func(c happened.Condition) bool {
			return c.What == happened.AboutAssignee || c.What == happened.AboutEpic
		})
	}
	return out, nil
}

// opensOther reports whether who opens the project a handler is of, "" for every
// one. Who another project's work is assigned to, and what its epics are called,
// is for who opens that project.
func (a *api) opensOther(ctx context.Context, who project.Actor, id string) bool {
	return who.Admin || (id != "" && a.Projects.Opens(ctx, who, id))
}

// last is a run as the reader may know it.
func last(admin, opens bool, r *projectrun.LastRun) *Run {
	if r == nil {
		return nil
	}
	out := &Run{ID: r.ID, Status: script.RunStatusFailed, At: r.At}
	switch r.Status {
	case script.RunStatusSucceeded, runwait.StatusApproved:
		out.Status = script.RunStatusSucceeded
	case script.RunStatusPending, script.RunStatusRunning, runwait.StatusWaiting:
		out.Status = script.RunStatusRunning
	case script.RunStatusFailed:
		f := runfact.For(admin, r.Trigger, r.Cause, r.Error)
		out.Error = f.Reason
		if opens && f.Message != "" {
			out.Error = f.Message
		}
	case script.RunStatusCanceled:
		out.Error = "Somebody stopped it."
	default:
		out.Error = "What it was about to write was not approved."
	}
	return out
}
