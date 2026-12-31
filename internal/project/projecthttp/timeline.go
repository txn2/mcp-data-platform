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
	Lines(ctx context.Context, actor project.Actor, a timeline.Ask) (*timeline.Lines, error)
	Table(ctx context.Context, actor project.Actor, a timeline.Ask) (*timeline.Table, error)
	Offer(ctx context.Context, actor project.Actor, a timeline.Ask) (*timeline.Offered, error)
}

// timelineAsk answers one of the Timeline page's questions (#3322).
func timelineAsk[T any](a *API, w http.ResponseWriter, r *http.Request, ask func(ctx context.Context, actor project.Actor, q timeline.Ask) (T, error)) {
	actor, q, ok := a.timelineQuery(w, r)
	if !ok {
		return
	}
	in := r.URL.Query()
	columns, _ := strconv.Atoi(in.Get("columns")) // anything else is the usual number
	out, err := ask(r.Context(), actor, timeline.Ask{
		Project: q.Project, From: q.From, To: q.To, Kinds: httpjson.Values(r, "kind"), What: httpjson.Values(r, "what"), People: httpjson.Values(r, "who"),
		Wrong: in.Get("wrong") == wordTrue, AllRuns: in.Get("all_runs") == wordTrue, Text: in.Get("q"), IncludeSubProjects: q.IncludeSubProjects,
		Limit: q.Limit, Cursor: q.Cursor, Zone: q.Zone, Columns: columns,
	})
	Answer(w, r, http.StatusOK, out, err)
}

const wordTrue = "true"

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
			FailedFirst: in.Get("failed_first") == wordTrue,
		}
		q.Limit, _ = strconv.Atoi(in.Get("limit")) // anything else is the default page
		q.From, q.To, err = timeline.Range(in.Get("from"), in.Get("to"), zone)
	}
	if err != nil {
		Fail(w, r, err)
		return actor, q, false
	}
	return actor, q, true
}

// timeline handles GET /api/v1/portal/projects/{id}/timeline.
//
// @Summary      A project's history
// @Description  What happened in the project and when, newest first (#3159): its own changes, the comments of the discussions the caller reads, and the releases, versions and runs of the linked work they may open, each as far as that item's own history shows it to them. An automation's runs are one entry for each day. Nothing the caller may not open is named, counted or hinted at. An attribute's entry names the attribute and never a value. An entry of a logbook says what it holds now, as the caller may read it. A comment's text is in comment, apart from the summary: it is what somebody wrote, how it begins, as it is now (#3735).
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
		Answer(w, r, http.StatusOK, page, err)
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
		Answer(w, r, http.StatusOK, marks, err)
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
// @Param        failed_first          query  boolean  false  "The failed runs before the others"
// @Success      200  {object}  timeline.Runs
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/timeline/runs [get]
func (a *API) timelineRuns(w http.ResponseWriter, r *http.Request) {
	if actor, q, ok := a.timelineQuery(w, r); ok {
		runs, err := a.Timeline.Runs(r.Context(), actor, q, r.URL.Query().Get("automation"))
		Answer(w, r, http.StatusOK, runs, err)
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
		Answer(w, r, http.StatusOK, choices, err)
	}
}

// timelineLines handles GET /api/v1/portal/projects/{id}/timeline/lines.
//
// @Summary      What happened in a project, as sentences
// @Description  The changes of a time, newest first, each as a sentence in parts, with how many lines and what they stand for (#3322). An automation's runs of a day are one line; days on which every run did well are only counted in quiet_runs unless all_runs is set. The versions of one thing that one automation, or one person's assistant, saved in one day are one line, where the newest of them is, with the versions in it (#3735). A comment is a line for whoever reads the discussion: note is how it begins, as text, and pictures those that came with it. Only what the caller may open is listed and counted.
// @Tags         Projects
// @Produce      json
// @Param        id                    path   string    true   "Project id"
// @Param        from                  query  string    false  "The first day, or the time it starts at; since the first change when omitted"
// @Param        to                    query  string    false  "The last day, or the time it ends before; the end of today when omitted"
// @Param        kind                  query  []string  false  "Only these kinds"  Enums(project, work, site, application, automation, asset, knowledge_page, resource, prompt)
// @Param        what                  query  []string  false  "Only these kinds of change, as .../timeline/offered lists them, such as work:close"
// @Param        who                   query  []string  false  "Only what these people did, by email, or an agent for them; - is the automations"
// @Param        wrong                 query  boolean   false  "Only failed runs and what was rolled back"
// @Param        q                     query  string    false  "Words that a sentence, its note, a whole comment or the name of who did it holds"
// @Param        all_runs              query  boolean   false  "Also the days on which every run did well"
// @Param        limit                 query  integer   false  "How many lines, 50 when omitted and at most 2000"
// @Param        cursor                query  string    false  "next_cursor of the page before"
// @Param        include_sub_projects  query  boolean   false  "Also every sub-project below"
// @Param        tz                    query  string    false  "The time zone days are cut in, by name; UTC when omitted"
// @Success      200  {object}  timeline.Lines
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/timeline/lines [get]
func (a *API) timelineLines(w http.ResponseWriter, r *http.Request) {
	timelineAsk(a, w, r, a.Timeline.Lines)
}

// timelineTable handles GET /api/v1/portal/projects/{id}/timeline/table.
//
// @Summary      What happened in a project, by kind and piece of time
// @Description  How many changes and runs of each kind there are in each piece of a time (#3322). The pieces are the shortest of 15 minutes to a year that need no more than the columns asked for. Versions that are one line are counted as one. Only what the caller may open is counted.
// @Tags         Projects
// @Produce      json
// @Param        id                    path   string    true   "Project id"
// @Param        from                  query  string    false  "The first day, or the time it starts at; since the first change when omitted"
// @Param        to                    query  string    false  "The last day, or the time it ends before; the end of today when omitted"
// @Param        kind                  query  []string  false  "Only these kinds"  Enums(project, work, site, application, automation, asset, knowledge_page, resource, prompt)
// @Param        what                  query  []string  false  "Only these kinds of change, as .../timeline/offered lists them, such as work:close"
// @Param        who                   query  []string  false  "Only what these people did, by email, or an agent for them; - is the automations"
// @Param        wrong                 query  boolean   false  "Only failed runs and what was rolled back"
// @Param        q                     query  string    false  "Words that a sentence, its note, a whole comment or the name of who did it holds"
// @Param        columns               query  integer   false  "How many columns there is room for, 30 when omitted and at most 200"
// @Param        include_sub_projects  query  boolean   false  "Also every sub-project below"
// @Param        tz                    query  string    false  "The time zone days are cut in, by name; UTC when omitted"
// @Success      200  {object}  timeline.Table
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/timeline/table [get]
func (a *API) timelineTable(w http.ResponseWriter, r *http.Request) {
	timelineAsk(a, w, r, a.Timeline.Table)
}

// timelineOffered handles GET /api/v1/portal/projects/{id}/timeline/offered.
//
// @Summary      What the filters of a project's timeline offer
// @Description  The kinds, the kinds of change and the people of everything the caller sees in the project, each with how much of it is in the time asked for, when the first change is and when the newest one before that time (#3322).
// @Tags         Projects
// @Produce      json
// @Param        id                    path   string    true   "Project id"
// @Param        from                  query  string    false  "The first day, or the time it starts at; since the first change when omitted"
// @Param        to                    query  string    false  "The last day, or the time it ends before; the end of today when omitted"
// @Param        include_sub_projects  query  boolean   false  "Also every sub-project below"
// @Param        tz                    query  string    false  "The time zone days are cut in, by name; UTC when omitted"
// @Success      200  {object}  timeline.Offered
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/timeline/offered [get]
func (a *API) timelineOffered(w http.ResponseWriter, r *http.Request) {
	timelineAsk(a, w, r, a.Timeline.Offer)
}
