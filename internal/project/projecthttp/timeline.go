package projecthttp

import (
	"context"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
)

// Timeline reads a project's history as one reader is shown it (#3159).
type Timeline interface {
	List(ctx context.Context, actor project.Actor, q timeline.Query) (*timeline.Page, error)
	Draw(ctx context.Context, actor project.Actor, q timeline.Query) (*timeline.Marks, error)
	Runs(ctx context.Context, actor project.Actor, q timeline.Query, automation string) (*timeline.Runs, error)
	Choices(ctx context.Context, actor project.Actor, q timeline.Query) (*timeline.Choices, error)
}

// timelineQuery reads the caller and what they ask of a project's history,
// answering the request itself when it cannot.
func (a *API) timelineQuery(w http.ResponseWriter, r *http.Request) (actor project.Actor, q timeline.Query, ok bool) {
	if actor, ok = a.actor(w, r); !ok {
		return actor, q, false
	}
	in := r.URL.Query()
	zone, err := timeline.Zone(in.Get("tz"))
	if err == nil {
		q = timeline.Query{
			Project: r.PathValue(pathID), Kinds: httpjson.Values(r, "kinds"), Actions: httpjson.Values(r, "actions"),
			Actor: in.Get("actor"), IncludeSubProjects: withSubProjects(r), Cursor: in.Get("cursor"), Zone: zone,
		}
		q.Limit, _ = strconv.Atoi(in.Get("limit")) // anything else is the default page
		q.From, q.To, err = timeline.Range(in.Get("from"), in.Get("to"), zone)
	}
	if err != nil {
		fail(w, r, err)
		return actor, q, false
	}
	return actor, q, true
}

// timeline handles GET /api/v1/portal/projects/{id}/timeline.
//
// @Summary      A project's history
// @Description  What happened in the project and when, newest first (#3159): its own changes, and the releases, versions and runs of the linked work the caller may open, each as far as that item's own history shows it to them. An automation's runs are one entry for each day. Nothing the caller may not open is named, counted or hinted at. An attribute's entry names the attribute and never a value.
// @Tags         Projects
// @Produce      json
// @Param        id                    path   string    true   "Project id"
// @Param        from                  query  string    false  "The first day, or the time entries start at"
// @Param        to                    query  string    false  "The last day, or the time entries are before"
// @Param        kinds                 query  []string  false  "Only these kinds"  Enums(project, site, application, automation, asset, knowledge_page, resource, prompt)
// @Param        actions               query  []string  false  "Only these actions, as GET .../timeline/filters lists them"
// @Param        actor                 query  string    false  "Only what this person, by email, or an agent for them did"
// @Param        include_sub_projects  query  boolean   false  "Also every sub-project below, each entry labeled with its project"
// @Param        limit                 query  integer   false  "How many entries, 50 when omitted and at most 200"
// @Param        cursor                query  string    false  "next_cursor of the page before"
// @Param        tz                    query  string    false  "The time zone days are cut in, by name; UTC when omitted"
// @Success      200  {object}  timeline.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/timeline [get]
func (a *API) timeline(w http.ResponseWriter, r *http.Request) {
	if actor, q, ok := a.timelineQuery(w, r); ok {
		page, err := a.Timeline.List(r.Context(), actor, q)
		answer(w, r, http.StatusOK, page, err)
	}
}

// timelineMarks handles GET /api/v1/portal/projects/{id}/timeline/marks.
//
// @Summary      What a project's timeline draws
// @Description  The changes of each kind in a range, counted where they stand together, with each day's runs and when the failed ones started (#3159). Only what the caller may open is counted. A range with no start begins at the first change they see, and one with no end is up to now. At most 500 failed runs are marked, the latest.
// @Tags         Projects
// @Produce      json
// @Param        id                    path   string    true   "Project id"
// @Param        from                  query  string    false  "The first day, or the time the range starts at"
// @Param        to                    query  string    false  "The last day, or the time the range ends before"
// @Param        kinds                 query  []string  false  "Only these kinds"  Enums(project, site, application, automation, asset, knowledge_page, resource, prompt)
// @Param        actions               query  []string  false  "Only these actions"
// @Param        actor                 query  string    false  "Only what this person, by email, or an agent for them did"
// @Param        include_sub_projects  query  boolean   false  "Also every sub-project below"
// @Param        tz                    query  string    false  "The time zone days are cut in, by name; UTC when omitted"
// @Success      200  {object}  timeline.Marks
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/timeline/marks [get]
func (a *API) timelineMarks(w http.ResponseWriter, r *http.Request) {
	if actor, q, ok := a.timelineQuery(w, r); ok {
		marks, err := a.Timeline.Draw(r.Context(), actor, q)
		answer(w, r, http.StatusOK, marks, err)
	}
}

// timelineRuns handles GET /api/v1/portal/projects/{id}/timeline/runs.
//
// @Summary      One linked automation's runs in a range
// @Description  The runs an automation's entry stands for, newest first: when each started, how it ended and where to open it (#3159). At most 500 are returned; total is how many there are. An automation the caller may not open is answered as missing.
// @Tags         Projects
// @Produce      json
// @Param        id                    path   string   true   "Project id"
// @Param        automation            query  string   true   "The automation's id, as the entry names it"
// @Param        from                  query  string   true   "The first day, or the time the range starts at"
// @Param        to                    query  string   true   "The last day, or the time the range ends before"
// @Param        include_sub_projects  query  boolean  false  "Also the automations every sub-project below links"
// @Success      200  {object}  timeline.Runs
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/timeline/runs [get]
func (a *API) timelineRuns(w http.ResponseWriter, r *http.Request) {
	if actor, q, ok := a.timelineQuery(w, r); ok {
		runs, err := a.Timeline.Runs(r.Context(), actor, q, r.URL.Query().Get("automation"))
		answer(w, r, http.StatusOK, runs, err)
	}
}

// timelineFilters handles GET /api/v1/portal/projects/{id}/timeline/filters.
//
// @Summary      What a project's timeline can be narrowed by
// @Description  The kinds, the actions and the people of the entries the caller sees, and no others (#3159).
// @Tags         Projects
// @Produce      json
// @Param        id                    path   string   true   "Project id"
// @Param        include_sub_projects  query  boolean  false  "Also every sub-project below"
// @Success      200  {object}  timeline.Choices
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/timeline/filters [get]
func (a *API) timelineFilters(w http.ResponseWriter, r *http.Request) {
	if actor, q, ok := a.timelineQuery(w, r); ok {
		choices, err := a.Timeline.Choices(r.Context(), actor, q)
		answer(w, r, http.StatusOK, choices, err)
	}
}
