package planhttp

import (
	"fmt"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/planned"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/span"
)

const wordTrue = "true"

// asked reads what a request asks of what is planned. A time without an end is
// up to today, as on the rest of a Timeline.
func asked(r *http.Request) (planned.Ask, error) {
	in := r.URL.Query()
	a := planned.Ask{
		Project: r.PathValue(pathID), IncludeSubProjects: in.Get("include_sub_projects") == wordTrue,
		Kinds: httpjson.Values(r, "kind"), What: httpjson.Values(r, "what"), People: httpjson.Values(r, "who"), Wrong: in.Get("wrong") == wordTrue, Text: in.Get("q"),
	}
	zone, err := span.Zone(in.Get("tz"))
	if err != nil {
		return a, fmt.Errorf("read the time asked for: %w", err)
	}
	from, to, err := span.Range(in.Get("from"), in.Get("to"), zone)
	if err != nil {
		return a, fmt.Errorf("read the time asked for: %w", err)
	}
	if to.IsZero() {
		to = span.EndOf(time.Now().In(zone))
	}
	if !from.IsZero() && !from.Before(to) {
		return a, &project.RefusedError{Msg: "The end date is before the start date."}
	}
	first, last := span.Days(from, to, zone)
	if from.IsZero() {
		first = ""
	}
	a.First, a.Last = first, last
	return a, nil
}

// planned handles GET /api/v1/portal/projects/{id}/timeline/planned.
//
// @Summary      What is planned on a project's Timeline
// @Description  The epics and work items with a start or a due date in the time, and the dates of the project and of the projects above it that the caller opens (#3594). An epic is there too when one of its work items is. A line with no due date goes on, and one with a due date alone is a point. The filters are the Timeline's: q looks in references, titles and the names of dates, who keeps what a person does or owns, and a choice of changes other than kind=work leaves everything out. undated is how many open work items of the project have neither date, when nothing is filtered.
// @Tags         Projects
// @Produce      json
// @Param        id                    path   string    true   "Project id"
// @Param        from                  query  string    false  "The first day, or the time it starts at"
// @Param        to                    query  string    false  "The last day, today when omitted"
// @Param        kind                  query  []string  false  "Kinds of change; planned work is work"
// @Param        what                  query  []string  false  "Kinds of change that leave planned work out"
// @Param        who                   query  []string  false  "Only what these people, by email, do or own"
// @Param        wrong                 query  boolean   false  "Only what failed: nothing planned"
// @Param        q                     query  string    false  "Words in a reference, a title or a date's name"
// @Param        include_sub_projects  query  boolean   false  "Also every sub-project below"
// @Param        tz                    query  string    false  "The time zone of the days, by name; UTC when omitted"
// @Success      200  {object}  planned.Planned
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/timeline/planned [get]
func (a *API) planned(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	ask, err := asked(r)
	if err != nil {
		answer(w, r, http.StatusOK, nil, err)
		return
	}
	out, err := a.Planned.Of(r.Context(), actor, ask)
	answer(w, r, http.StatusOK, out, err)
}

// myPlanned handles GET /api/v1/portal/my-timeline/planned.
//
// @Summary      What is planned for me
// @Description  The epics the caller owns, the work items assigned to them and the dates of the projects they are on the team of, in the time (#3598), each with its project. Only what they open now is there. The filters are those of a project's Timeline.
// @Tags         Notifications
// @Produce      json
// @Param        from  query  string    false  "The first day, or the time it starts at"
// @Param        to    query  string    false  "The last day, today when omitted"
// @Param        kind  query  []string  false  "Kinds of notification: any leaves planned work out"
// @Param        who   query  []string  false  "Only what these people, by email, do or own"
// @Param        q     query  string    false  "Words in a reference, a title or a date's name"
// @Param        tz    query  string    false  "The time zone of the days, by name; UTC when omitted"
// @Success      200  {object}  planned.Planned
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/my-timeline/planned [get]
func (a *API) myPlanned(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	a.planned(w, r, actor)
}
