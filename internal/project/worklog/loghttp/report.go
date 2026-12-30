package loghttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
)

func reportOf(r *http.Request) logreport.Asked {
	q := r.URL.Query()
	return logreport.Asked{
		Log: q.Get("log"), Show: q.Get("show"), Rows: q.Get("rows"), Columns: q.Get("columns"), From: q.Get("from"), To: q.Get("to"),
		Project: q.Get("project"), Currency: q.Get("currency"),
	}
}

// report handles GET /api/v1/portal/log-report.
//
// @Summary      A report over a log
// @Description  What a field of a log adds up to, or the number of its entries, by one thing down and one across, over the projects the caller opens (#3714). choices is what can be asked for: rows and columns are person, project, epic, work_item, month, field:<key> for a choice or yes/no field of the log, or attribute:<group>.<key> for an attribute of what the entries are on, taken from the item, then its epic, then its project. Each figure has the number of entries it counts, which .../entries lists with the same parameters. Amounts in several currencies are not added together: the answer is 400 with currencies until currency names one, and then counts no entry in another. A field for Leads only is there for somebody who leads every project of the report with entries, and is refused for anyone else as one that does not exist.
// @Tags         Logs
// @Produce      json
// @Param        log       query  string  true   "The log, by key"
// @Param        show      query  string  false  "A field that adds up, or count; the first such field when left out"
// @Param        rows      query  string  false  "What the rows are by; person when left out"
// @Param        columns   query  string  false  "What the columns are by; none when left out"
// @Param        from      query  string  false  "The first day, YYYY-MM-DD"
// @Param        to        query  string  false  "The last day, YYYY-MM-DD"
// @Param        project   query  string  false  "Only this project with its sub-projects"
// @Param        currency  query  string  false  "The currency of an amount"
// @Success      200  {object}  logreport.Report
// @Failure      400  {object}  Refusal
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/log-report [get]
func (a *API) report(r *http.Request, who project.Actor) (any, error) {
	return a.Reports.Read(r.Context(), who, reportOf(r))
}

// behind handles GET /api/v1/portal/log-report/entries.
//
// @Summary      The entries a figure of a report counts
// @Description  The entries of a report, the newest day first (#3714): those of one row, one column or both by their keys, where an empty key is the entries that have none, and all of them with neither. The other parameters are the report's.
// @Tags         Logs
// @Produce      json
// @Param        log       query  string   true   "The log, by key"
// @Param        show      query  string   false  "As in the report"
// @Param        rows      query  string   false  "As in the report"
// @Param        columns   query  string   false  "As in the report"
// @Param        from      query  string   false  "As in the report"
// @Param        to        query  string   false  "As in the report"
// @Param        project   query  string   false  "As in the report"
// @Param        currency  query  string   false  "As in the report"
// @Param        row       query  string   false  "The key of a row"
// @Param        column    query  string   false  "The key of a column"
// @Param        offset    query  integer  false  "How many to skip"
// @Param        limit     query  integer  false  "How many to list, 50 when left out and 1000 at most"
// @Success      200  {object}  logreport.Page
// @Failure      400  {object}  Refusal
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/log-report/entries [get]
func (a *API) behind(r *http.Request, who project.Actor) (any, error) {
	return a.Reports.Behind(r.Context(), who, reportOf(r), logreport.Behind{Row: named(r, "row"), Column: named(r, "column")}, part(r))
}

// named is a parameter that means something when it is there and empty.
func named(r *http.Request, key string) *string {
	q := r.URL.Query()
	if !q.Has(key) {
		return nil
	}
	v := q.Get(key)
	return &v
}

// file handles GET /api/v1/portal/log-report.csv.
//
// @Summary      Download the entries of a report
// @Description  The entries a report counts as a CSV file, one a line, the first day first (#3714). Without show it holds every entry, whatever their amounts are in. A length of time has a second column in minutes, and an amount one for its currency. A cell a spreadsheet would run as a formula is written as text.
// @Tags         Logs
// @Produce      text/csv
// @Param        log       query  string  true   "The log, by key"
// @Param        show      query  string  false  "As in the report; count when left out"
// @Param        from      query  string  false  "As in the report"
// @Param        to        query  string  false  "As in the report"
// @Param        project   query  string  false  "As in the report"
// @Param        currency  query  string  false  "As in the report"
// @Success      200  {file}    file
// @Failure      400  {object}  Refusal
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/log-report.csv [get]
func (a *API) file(w http.ResponseWriter, r *http.Request) {
	who, ok := a.caller(w, r)
	if !ok {
		return
	}
	f, err := a.Reports.File(r.Context(), who, reportOf(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	csvcell.Serve(w, r, f.Name, f.Columns, func(line csvcell.Line) error { return f.Lines(r.Context(), line) })
}
