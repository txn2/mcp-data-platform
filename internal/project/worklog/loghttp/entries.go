package loghttp

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
)

// argID names an entry, or what entries are on, in an address, and argLog a logbook.
const (
	argID  = "id"
	argLog = "log"
)

// Logs is the logbooks somebody sees.
type Logs struct {
	Logs []logdef.Log `json:"logs"`
}

// logs handles GET /api/v1/portal/logs.
//
// @Summary      List the logbooks
// @Description  The logbooks that are on in a project the caller opens, or that have an entry there, each with its fields (#3712). A logbook that is not on every project names the ones it is on in. A field that no longer takes values is left out, and so is one for Leads only for somebody who leads none of those projects. The list is empty where there are no logbooks.
// @Tags         Logbooks
// @Produce      json
// @Success      200  {object}  Logs
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/logs [get]
func (a *API) logs(r *http.Request, who project.Actor) (any, error) {
	list, err := a.Entries.List(r.Context(), who)
	return Logs{Logs: list}, err
}

// ProjectLogs is every logbook with whether a project has it on.
type ProjectLogs struct {
	Logs []worklog.ProjectLog `json:"logs"`
}

// inProject handles GET /api/v1/portal/projects/{id}/logs.
//
// @Summary      Which logbooks a project has on
// @Description  Every logbook, and whether it is on in the project (#3712): on every project, or turned on for this one or for the nearest project above it that says.
// @Tags         Logbooks
// @Produce      json
// @Param        id  path  string  true  "Project id"
// @Success      200  {object}  ProjectLogs
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/logs [get]
func (a *API) inProject(r *http.Request, who project.Actor) (any, error) {
	list, err := a.Entries.InProject(r.Context(), who, r.PathValue(argID))
	return ProjectLogs{Logs: list}, err
}

// Switch turns a logbook on or off.
type Switch struct {
	On bool `json:"on"`
}

// turn handles PUT /api/v1/portal/projects/{id}/logs/{log}.
//
// @Summary      Turn a logbook on or off for a project
// @Description  A Lead turns a logbook on or off for the project and the projects below it that do not say otherwise (#3712). Turned off, it takes no more entries there; the ones it has stay, and count. A logbook on every project cannot be turned off.
// @Tags         Logbooks
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Project id"
// @Param        log   path  string  true  "The logbook's key"
// @Param        body  body  Switch  true  "On or off"
// @Success      200  {object}  ProjectLogs
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/logs/{log} [put]
func (a *API) turn(r *http.Request, who project.Actor) (any, error) {
	var in Switch
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	list, err := a.Entries.Turn(r.Context(), who, r.PathValue(argID), r.PathValue(argLog), in.On)
	return ProjectLogs{Logs: list}, err
}

// logged handles GET /api/v1/portal/logged.
//
// @Summary      What is recorded on a project, an epic or a work item
// @Description  What each logbook's entries add up to there and beneath it (#3712), with the budget it is compared with, what is used and what is left or over (#3713); an epic counts its work items, and a project everything in it and in its sub-projects that the caller opens. recordable is the logbooks the caller records in there, for_others the ones where they record for somebody else, and fields what they fill in. above is the budget of a work item's epic when the item has none. A field or a budget for Leads only is left out for anyone else.
// @Tags         Logbooks
// @Produce      json
// @Param        kind  query  string  true  "What it is on"  Enums(project, epic, work_item)
// @Param        id    query  string  true  "Its id"
// @Success      200  {object}  worklog.LoggedOn
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/logged [get]
func (a *API) logged(r *http.Request, who project.Actor) (any, error) {
	q := r.URL.Query()
	return a.Entries.Logged(r.Context(), who, q.Get("kind"), q.Get(argID))
}

// part is the page a query asks for.
func part(r *http.Request) worklog.Part {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) // anything else is the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   // and the usual number
	return worklog.Part{Offset: offset, Limit: limit}
}

// list handles GET /api/v1/portal/log-entries.
//
// @Summary      List entries
// @Description  Entries of the projects the caller opens, the newest day first, with how many there are and what they add up to (#3712). kind and id keep those on one project, epic or work item, and under=true those beneath it too.
// @Tags         Logbooks
// @Produce      json
// @Param        kind    query  string   false  "What they are on"  Enums(project, epic, work_item)
// @Param        id      query  string   false  "Its id"
// @Param        under   query  boolean  false  "Also what is recorded beneath it"
// @Param        log     query  string   false  "Only this logbook's, by key"
// @Param        person  query  string   false  "Only this person's, by email; me for the caller's"
// @Param        from    query  string   false  "The first day, YYYY-MM-DD"
// @Param        to      query  string   false  "The last day, YYYY-MM-DD"
// @Param        offset  query  integer  false  "How many to skip"
// @Param        limit   query  integer  false  "How many to list, 50 when left out and 1000 at most"
// @Success      200  {object}  worklog.Page
// @Failure      400  {object}  Refusal
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/log-entries [get]
func (a *API) list(r *http.Request, who project.Actor) (any, error) {
	q := r.URL.Query()
	under, _ := strconv.ParseBool(q.Get("under")) // anything else is false
	return a.Entries.Find(r.Context(), who, worklog.Wanted{
		Kind: q.Get("kind"), ID: q.Get(argID), Under: under, Log: q.Get("log"), Person: strings.TrimSpace(q.Get("person")), From: q.Get("from"), To: q.Get("to"),
	}, part(r))
}

// NewEntries is the body of POST /api/v1/portal/log-entries.
type NewEntries struct {
	Entries []worklog.NewEntry `json:"entries"`
	// Again records an entry that is equal to one there is.
	Again bool `json:"again,omitempty"`
}

// add handles POST /api/v1/portal/log-entries.
//
// @Summary      Record entries
// @Description  Records up to 50 entries as one change (#3712): one that is refused refuses all of them, naming which it is and the field. A Member records their own entries, and somebody else's where the logbook lets Members; a Lead records anybody's who can open the project. person is the caller when left out and day is today. An entry equal to one there is (the same log, item, person, day and values) is not recorded: it is answered in existing, unless again is set. An entry with a key is recorded once for each logbook and key, however often it is sent. A note that holds a credential is refused.
// @Tags         Logbooks
// @Accept       json
// @Produce      json
// @Param        body  body  NewEntries  true  "The entries"
// @Success      200  {object}  worklog.Added  "Nothing was new"
// @Success      201  {object}  worklog.Added
// @Failure      400  {object}  Refusal
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/log-entries [post]
func (a *API) add(r *http.Request, who project.Actor) (any, error) {
	var in NewEntries
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	out, err := a.Entries.Add(r.Context(), who, in.Entries, in.Again)
	if err != nil || len(out.Entries) == 0 {
		return out, err
	}
	return created{out}, nil
}

// change handles PATCH /api/v1/portal/log-entries/{id}.
//
// @Summary      Change an entry
// @Description  Changes the values, day, person, note or item of an entry; what is left out stays, and null clears a value (#3712). Somebody changes their own entries and a Lead changes any. base_version is the version the change began from: another one by then is refused with 409, who changed it and when. The entry's history keeps what it held.
// @Tags         Logbooks
// @Accept       json
// @Produce      json
// @Param        id  path  string         true  "The entry's id"
// @Param        body   body  worklog.Patch  true  "What changes"
// @Success      200  {object}  worklog.Entry
// @Failure      400  {object}  Refusal
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/log-entries/{id} [patch]
func (a *API) change(r *http.Request, who project.Actor) (any, error) {
	var in worklog.Patch
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Entries.Update(r.Context(), who, r.PathValue(argID), in)
}

// remove handles DELETE /api/v1/portal/log-entries/{id}.
//
// @Summary      Delete an entry
// @Description  Deletes an entry with its history (#3712). Somebody deletes their own and a Lead any. One that somebody else changed meanwhile is not deleted: the answer is 409 with who changed it and when. undo is what brings it back for a while, to the person who deleted it.
// @Tags         Logbooks
// @Produce      json
// @Param        id  path  string  true  "The entry's id"
// @Success      200  {object}  worklog.Removed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/log-entries/{id} [delete]
func (a *API) remove(r *http.Request, who project.Actor) (any, error) {
	return a.Entries.Remove(r.Context(), who, r.PathValue(argID))
}

// Changes is an entry's history.
type Changes struct {
	Changes []worklog.Change `json:"changes"`
}

// history handles GET /api/v1/portal/log-entries/{id}/history.
//
// @Summary      Read an entry's history
// @Description  Each change of an entry, the first one first, with what it held before and after, of what changed alone (#3712). A field for Leads only is left out for anyone else.
// @Tags         Logbooks
// @Produce      json
// @Param        id  path  string  true  "The entry's id"
// @Success      200  {object}  Changes
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/log-entries/{id}/history [get]
func (a *API) history(r *http.Request, who project.Actor) (any, error) {
	list, err := a.Entries.History(r.Context(), who, r.PathValue(argID))
	return Changes{Changes: list}, err
}

// mine handles GET /api/v1/portal/my-entries.
//
// @Summary      The caller's own entries
// @Description  What the caller recorded, or somebody recorded for them, by day, the newest first, with what each day and all of them add up to (#3712).
// @Tags         Logbooks
// @Produce      json
// @Param        from  query  string  true  "The first day, YYYY-MM-DD"
// @Param        to    query  string  true  "The last day, YYYY-MM-DD, at most 100 days later"
// @Success      200  {object}  worklog.Mine
// @Failure      400  {object}  Refusal
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/my-entries [get]
func (a *API) mine(r *http.Request, who project.Actor) (any, error) {
	q := r.URL.Query()
	return a.Entries.MyEntries(r.Context(), who, q.Get("from"), q.Get("to"))
}
