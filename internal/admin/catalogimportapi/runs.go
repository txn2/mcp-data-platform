package catalogimportapi

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogimport"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogimport/skipped"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// The types of a refused start, by the field the page says it beside.
const (
	problemRefused = "urn:mcp-data-platform:problem:datahub-token"
	problemAddress = "urn:mcp-data-platform:problem:datahub-address"
)

// check asks DataHub whether it answers and takes the token, so an
// administrator learns it beside the field and not from a run that failed. It
// writes the answer when it does not. The request goes where the import's own
// go, under the same rules.
func (h *handler) check(w http.ResponseWriter, r *http.Request, configured bool, address, token string) bool {
	err := h.cfg.Runner.Check(r.Context(), address, token)
	if errors.Is(err, catalogimport.ErrNoSource) {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return false
	}
	asked := cmp.Or(address, h.cfg.Runner.Configured())
	h.record(r, asked, err)
	if err == nil {
		return true
	}
	kind, msg := problemAddress, "DataHub could not be reached at this address. Check the address."
	switch refused := errors.Is(err, catalogimport.ErrToken); {
	case refused && configured:
		kind, msg = problemRefused, "DataHub rejected the token in the configuration of this portal. Change it there, or choose “Other DataHub” and enter a token."
	case refused:
		kind, msg = problemRefused, "DataHub rejected this token. Create a new token in DataHub and enter it here."
	case configured:
		msg = "The DataHub in the configuration of this portal could not be reached. Try again later, or check the address in the configuration."
	}
	slog.WarnContext(r.Context(), "catalog import: DataHub was not usable", "error", logsan.SanitizeForLog(apiknowledge.Scrub(err.Error(), asked)))
	p := httpjson.Problem(http.StatusBadRequest, msg)
	p.Type = kind
	httpjson.WriteProblem(w, http.StatusBadRequest, p)
	return false
}

// record keeps who had the portal ask which DataHub, and what came of it.
func (h *handler) record(r *http.Request, address string, checked error) {
	if h.cfg.Audit == nil {
		return
	}
	ev := audit.NewEvent("catalog_import_check")
	ev.UserID, ev.UserEmail = h.author(r), h.author(r)
	ev.EventKind, ev.Source, ev.Transport = audit.EventTypeAdmin, "admin", "http"
	ev.Parameters = map[string]any{"address": apiknowledge.DisplayURL(address)}
	ev.Authorized, ev.Success = true, checked == nil
	if checked != nil {
		ev.ErrorMessage = apiknowledge.Scrub(checked.Error(), address)
	}
	if err := h.cfg.Audit.Log(r.Context(), *ev); err != nil {
		slog.WarnContext(r.Context(), "catalog import: audit log failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}

// shown is a run as it is answered: a stored address is shown without a name, a
// password or a query, also in an error.
func shown(run catalogimport.Run) catalogimport.Run {
	run.Error = apiknowledge.Scrub(run.Error, run.SourceURL)
	run.SourceURL = apiknowledge.DisplayURL(run.SourceURL)
	return run
}

// configured is the DataHub of the configuration as it is answered.
func (h *handler) configured() string { return apiknowledge.DisplayURL(h.cfg.Runner.Configured()) }

// RunRow is an import with what the list shows of it.
type RunRow struct {
	catalogimport.Run
	// NotImported is how many things were left out.
	NotImported int `json:"not_imported"`
	// StartsAgain is set for an import of the configured DataHub that did not
	// finish: the portal starts it again after its next scan.
	StartsAgain bool `json:"starts_again"`
}

// RunPage is one page of the imports.
type RunPage struct {
	Items []RunRow `json:"items"`
	listquery.Counts
	// Configured is the DataHub the configuration names, empty for none, and
	// Imported whether it was imported.
	Configured string `json:"configured,omitempty"`
	Imported   bool   `json:"configured_imported"`
}

var statusLabels = map[string]string{
	catalogimport.StatusRunning: "Running", catalogimport.StatusFinished: "Finished", catalogimport.StatusFailed: "Failed",
	catalogimport.StatusStopped: "Stopped", catalogimport.StatusInterrupted: "Interrupted",
}

// startedBy names who started a run; one of the platform's own has no person.
func startedBy(r RunRow) string {
	if r.StartedBy == catalogimport.StartedByUpgrade {
		return ""
	}
	return r.StartedBy
}

func written(r RunRow) int {
	if r.Report == nil {
		return 0
	}
	return r.Report.AspectsWritten
}

var runRows = listquery.Memory[RunRow]{
	Text: func(r RunRow) []string {
		return []string{r.SourceURL, statusLabels[r.Status], r.Error}
	},
	Owners: func(r RunRow) []listquery.Owner { return []listquery.Owner{{Address: cmp.Or(startedBy(r), "Portal")}} },
	Filters: map[string]func(RunRow) []string{
		"status":     func(r RunRow) []string { return []string{r.Status} },
		"started_by": func(r RunRow) []string { return []string{startedBy(r)} },
	},
	Times: map[string]func(RunRow) time.Time{"started": func(r RunRow) time.Time { return r.StartedAt }},
	Labels: map[string]func(string) string{
		"status":     func(v string) string { return cmp.Or(statusLabels[v], v) },
		"started_by": func(v string) string { return cmp.Or(v, "Portal") },
	},
	Sorts: map[string]func(a, b RunRow) int{
		"started":      func(a, b RunRow) int { return a.StartedAt.Compare(b.StartedAt) },
		"name":         func(a, b RunRow) int { return strings.Compare(a.SourceURL, b.SourceURL) },
		"written":      func(a, b RunRow) int { return cmp.Compare(written(a), written(b)) },
		"not_imported": func(a, b RunRow) int { return cmp.Compare(a.NotImported, b.NotImported) },
	},
	Default: func(a, b RunRow) int { return cmp.Or(b.StartedAt.Compare(a.StartedAt), strings.Compare(a.ID, b.ID)) },
}

// listRuns handles GET /api/v1/admin/catalog/imports/list.
//
// @Summary      List every DataHub import
// @Description  Returns a page of all imports from DataHub, the newest first, each with its status (running, finished, failed, stopped or interrupted by a restart of the portal), how far a running one is, and its counts without the list of what was skipped. Also says which DataHub the configuration names and whether it was imported.
// @Tags         Catalog
// @Produce      json
// @Param        q             query  string  false  "Words to find in the address, the person, the status and the error"
// @Param        f.status      query  string  false  "running, finished, failed, stopped or interrupted; repeatable"
// @Param        f.started_by  query  string  false  "Who started it; empty for the portal; repeatable"
// @Param        f.started     query  string  false  "When it was started: 24h, 7d, 30d or days"
// @Param        tz            query  string  false  "Time zone of the days"
// @Param        sort          query  string  false  "started, name, written or not_imported"
// @Param        page          query  int     false  "Page, from 1"
// @Param        per_page      query  int     false  "Page size (default 50, at most 200)"
// @Success      200  {object}  RunPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/imports/list [get]
func (h *handler) listRuns(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, runRows.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	rows, imported, err := h.rows(r.Context(), "")
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the imports failed")
		return
	}
	out := RunPage{Configured: h.configured(), Imported: imported}
	out.Items, out.Counts = runRows.Of(rows, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// exportRuns handles GET /api/v1/admin/catalog/imports/list/export.
//
// @Summary      Download the list of DataHub imports
// @Description  Returns every import that the list has with the same q, f.* and sort, not only one page of it, as a CSV file, one line each with its counts. Times are in UTC. What an import left out is another file, at /admin/catalog/imports/{id}/skipped.csv.
// @Tags         Catalog
// @Produce      text/csv
// @Param        q             query  string  false  "Words, as in the list"
// @Param        f.status      query  string  false  "running, finished, failed, stopped or interrupted; repeatable"
// @Param        f.started_by  query  string  false  "Who started it; empty for the portal; repeatable"
// @Param        f.started     query  string  false  "When it was started: 24h, 7d, 30d or days"
// @Param        tz            query  string  false  "Time zone of the days"
// @Param        sort          query  string  false  "As in the list"
// @Success      200  {file}    file
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/imports/list/export [get]
func (h *handler) exportRuns(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, runRows.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	rows, _, err := h.rows(r.Context(), "")
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the imports failed")
		return
	}
	csvcell.Serve(w, r, "datahub-imports-"+time.Now().UTC().Format(time.DateOnly), runColumns, func(line csvcell.Line) error {
		for _, row := range runRows.Every(rows, req) {
			if err := line(row.cells()...); err != nil {
				return err
			}
		}
		return nil
	})
}

var runColumns = []string{
	"Started", "Finished", "DataHub", "Status", "Started by", "Tables read", "Tables imported", "Written",
	"Already up to date", "Kept", "Skipped", "Problem",
}

func (r RunRow) cells() []string {
	rep := cmp.Or(r.Report, &catalogimport.Report{})
	return []string{
		csvcell.Time(&r.StartedAt), csvcell.Time(r.FinishedAt), r.SourceURL, cmp.Or(statusLabels[r.Status], r.Status),
		cmp.Or(startedBy(r), "Portal"), strconv.Itoa(rep.Datasets.Read), strconv.Itoa(rep.Datasets.Imported),
		strconv.Itoa(rep.AspectsWritten), strconv.Itoa(rep.AspectsUnchanged), strconv.Itoa(rep.AspectsKept),
		strconv.Itoa(r.NotImported), r.Error,
	}
}

func (h *handler) rows(ctx context.Context, id string) ([]RunRow, bool, error) {
	runs, err := h.cfg.Runner.List(ctx, id)
	if err != nil {
		return nil, false, err
	}
	imported, err := h.cfg.Runner.Imported(ctx)
	if err != nil {
		return nil, false, err
	}
	configured := h.cfg.Runner.Configured()
	rows := make([]RunRow, 0, len(runs))
	for _, run := range runs {
		row := RunRow{Run: shown(run)}
		if run.Report != nil {
			for _, n := range run.Report.SkippedByCode {
				row.NotImported += n
			}
		}
		row.StartsAgain = !imported && configured != "" && run.SourceURL == configured &&
			run.Status != catalogimport.StatusRunning && run.Status != catalogimport.StatusFinished
		rows = append(rows, row)
	}
	return rows, imported, nil
}

// one handles GET /api/v1/admin/catalog/imports/{id}.
//
// @Summary      Get one DataHub import
// @Description  Returns an import with its status, how far it is while it runs (step of steps, and the tables done of all), and its report, with what was skipped counted by code. What was skipped itself is read from its own list.
// @Tags         Catalog
// @Produce      json
// @Param        id   path      string  true  "Import ID"
// @Success      200  {object}  RunRow
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/imports/{id} [get]
func (h *handler) one(w http.ResponseWriter, r *http.Request) {
	if row, ok := h.found(w, r); ok {
		httpjson.WriteJSON(w, http.StatusOK, row)
	}
}

// found reads the import of the request, answering 404 when there is none.
func (h *handler) found(w http.ResponseWriter, r *http.Request) (RunRow, bool) {
	var none RunRow
	id := r.PathValue("id")
	if id == "" {
		httpjson.WriteError(w, http.StatusNotFound, "no such import")
		return none, false
	}
	rows, _, err := h.rows(r.Context(), id)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the import failed")
		return none, false
	}
	if len(rows) == 0 {
		httpjson.WriteError(w, http.StatusNotFound, "no such import")
		return none, false
	}
	return rows[0], true
}

// stop handles POST /api/v1/admin/catalog/imports/{id}/stop.
//
// @Summary      Stop a DataHub import
// @Description  Asks a running import to stop, whichever replica runs it, and answers 202; its status is stopped a moment later. What it imported until then stays. An import of the configured DataHub is started again after the next scan until one has finished.
// @Tags         Catalog
// @Produce      json
// @Param        id   path      string  true  "Import ID"
// @Success      202  {object}  httpjson.StatusResponse
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/imports/{id}/stop [post]
func (h *handler) stop(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.found(w, r); !ok {
		return
	}
	err := h.cfg.Runner.StopRun(r.Context(), r.PathValue("id"), h.author(r))
	switch {
	case errors.Is(err, catalogimport.ErrNoRun):
		httpjson.WriteError(w, http.StatusConflict, "This import is no longer running.")
	case err != nil:
		httpjson.WriteError(w, http.StatusInternalServerError, "stopping the import failed")
	default:
		httpjson.WriteJSON(w, http.StatusAccepted, httpjson.StatusResponse{Status: "stopping"})
	}
}

// SkippedPage is one page of what an import did not carry over.
type SkippedPage struct {
	Items []*skipped.Item `json:"items"`
	listquery.Counts
}

// listSkipped handles GET /api/v1/admin/catalog/imports/{id}/skipped.
//
// @Summary      List what an import did not carry over
// @Description  Returns a page of everything an import left out, each with its kind and name, the reason and its code, and the page, memory, insight, call or table it was found in.
// @Tags         Catalog
// @Produce      json
// @Param        id        path   string  true   "Import ID"
// @Param        q         query  string  false  "Words to find in the name"
// @Param        f.code    query  string  false  "not_cataloged, not_scanned, tableau, not_imported, unsupported, kept, no_column, unreadable or invalid; repeatable"
// @Param        f.kind    query  string  false  "What DataHub calls it: dataset, glossaryTerm, ...; repeatable"
// @Param        sort      query  string  false  "name, kind or reason"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Page size (default 50, at most 200)"
// @Success      200  {object}  SkippedPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/imports/{id}/skipped [get]
func (h *handler) listSkipped(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, skipped.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	run, ok := h.found(w, r)
	if !ok {
		return
	}
	var out SkippedPage
	if out.Items, out.Counts, err = h.cfg.Skipped.List(r.Context(), run.ID, req); err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading what was not imported failed")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// downloadSkipped handles GET /api/v1/admin/catalog/imports/{id}/skipped.csv.
//
// @Summary      Download what an import did not carry over
// @Description  Returns everything an import left out as a CSV file, one line each.
// @Tags         Catalog
// @Produce      text/csv
// @Param        id   path  string  true  "Import ID"
// @Success      200  {file}    file
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/imports/{id}/skipped.csv [get]
func (h *handler) downloadSkipped(w http.ResponseWriter, r *http.Request) {
	run, ok := h.found(w, r)
	if !ok {
		return
	}
	columns := []string{"Kind", "Name", "Reason", "Detail", "Found in", "Found in name", "DataHub name"}
	csvcell.Serve(w, r, "not-imported-"+run.StartedAt.UTC().Format(time.DateOnly), columns, func(line csvcell.Line) error {
		return h.cfg.Skipped.Each(r.Context(), run.ID, func(it *skipped.Item) error {
			place := it.Place
			if place == nil {
				place = &skipped.Place{}
			}
			return line(it.Kind, it.Name, it.Reason, it.Aspect, place.Kind, place.Name, it.URN)
		})
	})
}
