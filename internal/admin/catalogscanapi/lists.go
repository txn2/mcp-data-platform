package catalogscanapi

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogscan"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// The results of a connection's last scan, the ones to look at first.
const (
	resultFailed   = "failed"
	resultPartly   = "partly"
	resultNothing  = "nothing"
	resultNew      = "new"
	resultComplete = "complete"
)

var results = []string{resultFailed, resultPartly, resultNothing, resultNew, resultComplete}

var resultLabels = map[string]string{
	resultFailed: "Failed", resultPartly: "Incomplete", resultNothing: "No items found",
	resultNew: "Not scanned yet", resultComplete: "Complete",
}

var kindLabels = map[string]string{
	catalogscan.KindTrino: "Trino", catalogscan.KindAPI: "API", catalogscan.KindGraphQL: "GraphQL",
}

func label(of map[string]string) func(string) string {
	return func(v string) string { return cmp.Or(of[v], v) }
}

// ScanRow is a connection that can be scanned and what its last scan did.
type ScanRow struct {
	ConnectionKind string `json:"connection_kind" example:"trino"`
	Connection     string `json:"connection" example:"warehouse"`
	// Result is complete, partly (some parts could not be read), failed,
	// nothing (read, and it has nothing) or new (not scanned yet).
	Result string `json:"result" example:"partly"`
	// Found and Removed are the tables or operations the scan found, and those
	// it no longer found.
	Found   int    `json:"found"`
	Removed int    `json:"removed"`
	Error   string `json:"error,omitempty"`
	// Unread are the parts that could not be read.
	Unread     []catalogscan.Unread `json:"unread"`
	StartedAt  *time.Time           `json:"started_at,omitempty"`
	FinishedAt *time.Time           `json:"finished_at,omitempty"`
	// TookSeconds is how long it took.
	TookSeconds float64 `json:"took_seconds"`
	// Kept is, after a failed scan, how many tables or operations the catalog
	// still has from earlier ones.
	Kept int `json:"kept"`
	// Scanning is reading, waiting or empty.
	Scanning string `json:"scanning,omitempty" example:"reading"`
	// LeftOut are the parts the settings leave out.
	LeftOut []string `json:"left_out"`
}

func (r ScanRow) name() catalogscan.ConnectionName {
	return catalogscan.ConnectionName{Kind: r.ConnectionKind, Name: r.Connection}
}

// Progress is a scan under way.
type Progress struct {
	// Everything is set for a scan of all connections, and unset when only
	// single ones are being scanned.
	Everything bool `json:"everything"`
	Finished   int  `json:"finished" example:"3"`
	Total      int  `json:"total" example:"12"`
}

// ScanPage is one page of the connections, and where the scans are.
type ScanPage struct {
	Items []ScanRow `json:"items"`
	listquery.Counts
	State catalogscan.State `json:"state"`
	// Running is the scan under way, absent when there is none.
	Running      *Progress `json:"running,omitempty"`
	ScanInterval string    `json:"scan_interval" example:"6h"`
}

var scanRows = listquery.Memory[ScanRow]{
	Text: func(r ScanRow) []string {
		out := make([]string, 0, len(r.Unread))
		out = append(out, r.Connection, label(kindLabels)(r.ConnectionKind), resultLabels[r.Result], r.Error)
		for _, u := range r.Unread {
			out = append(out, u.Path, u.Error)
		}
		return out
	},
	Name: func(r ScanRow) []string { return []string{r.Connection} },
	Filters: map[string]func(ScanRow) []string{
		fieldResult: func(r ScanRow) []string { return []string{r.Result} },
		fieldKind:   func(r ScanRow) []string { return []string{r.ConnectionKind} },
		"removed":   func(r ScanRow) []string { return []string{yesNo(r.Removed > 0)} },
	},
	Labels: map[string]func(string) string{fieldResult: label(resultLabels), fieldKind: label(kindLabels)},
	Sorts: map[string]func(a, b ScanRow) int{
		fieldResult: func(a, b ScanRow) int {
			return cmp.Compare(slices.Index(results, a.Result), slices.Index(results, b.Result))
		},
		"name": func(a, b ScanRow) int {
			return strings.Compare(strings.ToLower(a.Connection), strings.ToLower(b.Connection))
		},
		fieldKind:  func(a, b ScanRow) int { return strings.Compare(a.ConnectionKind, b.ConnectionKind) },
		"found":    func(a, b ScanRow) int { return cmp.Compare(a.Found, b.Found) },
		"removed":  func(a, b ScanRow) int { return cmp.Compare(a.Removed, b.Removed) },
		"took":     func(a, b ScanRow) int { return cmp.Compare(a.TookSeconds, b.TookSeconds) },
		"finished": func(a, b ScanRow) int { return timeOf(a.FinishedAt).Compare(timeOf(b.FinishedAt)) },
	},
	Default: func(a, b ScanRow) int {
		return cmp.Or(cmp.Compare(slices.Index(results, a.Result), slices.Index(results, b.Result)),
			strings.Compare(strings.ToLower(a.Connection), strings.ToLower(b.Connection)),
			strings.Compare(a.Connection, b.Connection), strings.Compare(a.ConnectionKind, b.ConnectionKind))
	},
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// listScanRows handles GET /api/v1/admin/catalog/scans/list.
//
// @Summary      List the connections that can be scanned
// @Description  Returns a page of every connection that can be scanned, the ones that were never scanned too, with what the last scan did, problems first; when the last scan of everything began and ended and when the next one is due; and how far a scan under way is.
// @Tags         Catalog
// @Produce      json
// @Param        q          query  string  false  "Words to find in the name, the type, the result and the reasons"
// @Param        f.result   query  string  false  "complete, partly, failed, nothing or new; repeatable"
// @Param        f.kind     query  string  false  "trino, api or graphql; repeatable"
// @Param        f.removed  query  string  false  "yes for connections where something was no longer found"
// @Param        sort       query  string  false  "result, name, kind, found, removed, took or finished; a minus before it for the other way round"
// @Param        page       query  int     false  "Page, from 1"
// @Param        per_page   query  int     false  "Page size (default 50, at most 200)"
// @Success      200  {object}  ScanPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/scans/list [get]
func (h *handler) listScanRows(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, scanRows.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	out, rows, err := h.scans(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading catalog scans failed")
		return
	}
	out.Items, out.Counts = scanRows.Of(rows, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// exportScanRows handles GET /api/v1/admin/catalog/scans/list/export.
//
// @Summary      Download the connections of a scan list
// @Description  Returns every connection that the list has with the same q, f.* and sort, not only one page of it, as a CSV file: one line each with what the last scan did. Times are in UTC.
// @Tags         Catalog
// @Produce      text/csv
// @Param        q          query  string  false  "Words, as in the list"
// @Param        f.result   query  string  false  "complete, partly, failed, nothing or new; repeatable"
// @Param        f.kind     query  string  false  "trino, api or graphql; repeatable"
// @Param        f.removed  query  string  false  "yes for connections where something was no longer found"
// @Param        sort       query  string  false  "As in the list"
// @Success      200  {file}    file
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/scans/list/export [get]
func (h *handler) exportScanRows(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, scanRows.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, rows, err := h.scans(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading catalog scans failed")
		return
	}
	csvcell.Serve(w, r, "catalog-scans-"+time.Now().UTC().Format(time.DateOnly), scanColumns, func(line csvcell.Line) error {
		for _, row := range scanRows.Every(rows, req) {
			if err := line(row.cells()...); err != nil {
				return err
			}
		}
		return nil
	})
}

var scanColumns = []string{
	"Connection", "Type", "Result", "Found", "No longer found", "Still in the catalog", "Problem", "Could not be loaded",
	"Started", "Finished", "Seconds", "Excluded",
}

func (r ScanRow) cells() []string {
	unread := make([]string, 0, len(r.Unread))
	for _, u := range r.Unread {
		unread = append(unread, u.Path+": "+u.Error)
	}
	return []string{
		r.Connection, label(kindLabels)(r.ConnectionKind), resultLabels[r.Result], strconv.Itoa(r.Found), strconv.Itoa(r.Removed),
		strconv.Itoa(r.Kept), r.Error, strings.Join(unread, "\n"), csvcell.Time(r.StartedAt), csvcell.Time(r.FinishedAt),
		strconv.FormatFloat(r.TookSeconds, 'f', -1, float64Bits), strings.Join(r.LeftOut, "\n"),
	}
}

// scans reads every connection with its last scan.
func (h *handler) scans(ctx context.Context) (ScanPage, []ScanRow, error) {
	var page ScanPage
	set, err := h.cfg.Store.Get(ctx)
	if err != nil {
		return page, nil, err
	}
	page.ScanInterval = set.ScanInterval
	var outcomes []catalogscan.Outcome
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		page.State, err = h.cfg.Store.State(gctx, set.Interval())
		return err
	})
	g.Go(func() (err error) {
		outcomes, err = h.cfg.Store.Outcomes(gctx)
		return err
	})
	if err := g.Wait(); err != nil {
		return page, nil, fmt.Errorf("reading the last scans: %w", err)
	}
	last := map[catalogscan.ConnectionName]catalogscan.Outcome{}
	for _, o := range outcomes {
		last[catalogscan.ConnectionName{Kind: o.ConnectionKind, Name: o.Connection}] = o
	}
	var rows []ScanRow
	var failed []catalogscan.ConnectionName
	for _, c := range h.cfg.Scanner.Connections() {
		o, scanned := last[c]
		row := rowOf(c, o, scanned, page.State)
		row.LeftOut = leftOut(set, c)
		if row.Result == resultFailed {
			failed = append(failed, c)
		}
		rows = append(rows, row)
	}
	kept, err := h.cfg.Store.Kept(ctx, failed)
	if err != nil {
		return page, nil, err
	}
	for i := range rows {
		rows[i].Kept = kept[rows[i].name()]
	}
	page.Running = progressOf(rows, page.State)
	return page, rows, nil
}

func rowOf(c catalogscan.ConnectionName, o catalogscan.Outcome, scanned bool, state catalogscan.State) ScanRow {
	row := ScanRow{ConnectionKind: c.Kind, Connection: c.Name, Result: resultNew, Unread: []catalogscan.Unread{}}
	if reading, ok := state.Work[c]; ok {
		row.Scanning = "waiting"
		if reading {
			row.Scanning = "reading"
		}
	}
	if !scanned {
		return row
	}
	row.Found, row.Removed, row.Error, row.Unread = o.Datasets, o.Removed, o.Error, o.Unread
	row.StartedAt, row.FinishedAt = &o.StartedAt, &o.FinishedAt
	row.TookSeconds = o.FinishedAt.Sub(o.StartedAt).Seconds()
	switch {
	case o.Error != "":
		row.Result = resultFailed
	case len(o.Unread) > 0:
		row.Result = resultPartly
	case o.Datasets == 0:
		row.Result = resultNothing
	default:
		row.Result = resultComplete
	}
	return row
}

func leftOut(set catalogscan.Settings, c catalogscan.ConnectionName) []string {
	out := []string{}
	for _, x := range set.Exclusions {
		if x.ConnectionKind == c.Kind && x.Connection == c.Name {
			out = append(out, x.Entries...)
		}
	}
	return out
}

// progressOf counts the scan under way: all connections, or only those being
// scanned.
func progressOf(rows []ScanRow, state catalogscan.State) *Progress {
	open := 0
	for _, r := range rows {
		if r.Scanning != "" {
			open++
		}
	}
	switch {
	case open == 0:
		return nil
	case state.Everything:
		return &Progress{Everything: true, Finished: len(rows) - open, Total: len(rows)}
	default:
		return &Progress{Total: open}
	}
}

// PartList is the parts of a connection that can be left out.
type PartList struct {
	Items []catalogscan.Part `json:"items"`
	// Total is how many match; the list holds the first 200.
	Total int `json:"total"`
}

// listParts handles GET /api/v1/admin/catalog/scans/parts.
//
// @Summary      Find parts of a connection to leave out
// @Description  Returns the catalogs, schemas and tables, or the operations, that the last scan found on a connection, the widest first, up to 200, each with how many tables or operations it holds. A name that is not among them can be left out too.
// @Tags         Catalog
// @Produce      json
// @Param        kind        query  string  true   "Connection kind"
// @Param        connection  query  string  true   "Connection name"
// @Param        q           query  string  false  "Words of the name"
// @Success      200  {object}  PartList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/scans/parts [get]
func (h *handler) listParts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	c := catalogscan.ConnectionName{Kind: q.Get(fieldKind), Name: q.Get(fieldConnection)}
	if c.Kind == "" || c.Name == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "kind and connection are required")
		return
	}
	items, total, err := h.cfg.Store.Parts(r.Context(), c, strings.Fields(q.Get("q")))
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the parts of the connection failed")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, PartList{Items: items, Total: total})
}

// The states of a schema document.
const (
	documentRead    = "read"
	documentMissing = "missing"
	documentDeleted = "connection_deleted"
)

// DocumentRow is a schema document and whether scans still read it.
type DocumentRow struct {
	catalog.SchemaDocument
	// Format is openapi_yaml, openapi_json or graphql.
	Format string `json:"format" example:"openapi_yaml"`
	// State is read, missing (the last scan did not find it any more) or
	// connection_deleted.
	State string `json:"state" example:"read"`
	// Changes is how often a scan read another content.
	Changes int `json:"changes"`
}

// DocumentPage is one page of the schema documents.
type DocumentPage struct {
	Items []DocumentRow `json:"items"`
	listquery.Counts
}

var formatLabels = map[string]string{
	"openapi_yaml": "OpenAPI, YAML", "openapi_json": "OpenAPI, JSON", "graphql": "GraphQL schema",
}

func documentName(d DocumentRow) string { return strings.ToLower(d.Connection) }

var documentRows = listquery.Memory[DocumentRow]{
	Text: func(d DocumentRow) []string {
		return []string{d.Filename, d.Connection, formatLabels[d.Format], label(kindLabels)(d.ConnectionKind)}
	},
	Name: func(d DocumentRow) []string { return []string{d.Connection, d.Filename} },
	Filters: map[string]func(DocumentRow) []string{
		fieldConnection: func(d DocumentRow) []string { return []string{d.ConnectionKind + "/" + d.Connection} },
		"format":        func(d DocumentRow) []string { return []string{d.Format} },
		"state":         func(d DocumentRow) []string { return []string{d.State} },
	},
	Labels: map[string]func(string) string{
		fieldConnection: func(v string) string { _, name, _ := strings.Cut(v, "/"); return name },
		"format":        label(formatLabels),
		"state": label(map[string]string{
			documentRead: "Available", documentMissing: "Not found by the last scan", documentDeleted: "Connection deleted",
		}),
	},
	Sorts: map[string]func(a, b DocumentRow) int{
		fieldConnection: func(a, b DocumentRow) int { return strings.Compare(documentName(a), documentName(b)) },
		"name": func(a, b DocumentRow) int {
			return strings.Compare(strings.ToLower(a.Filename), strings.ToLower(b.Filename))
		},
		"size":    func(a, b DocumentRow) int { return cmp.Compare(a.SizeBytes, b.SizeBytes) },
		"changes": func(a, b DocumentRow) int { return cmp.Compare(a.Changes, b.Changes) },
		"changed": func(a, b DocumentRow) int { return a.UpdatedAt.Compare(b.UpdatedAt) },
	},
	Default: func(a, b DocumentRow) int {
		return cmp.Or(strings.Compare(documentName(a), documentName(b)), strings.Compare(a.Filename, b.Filename),
			strings.Compare(a.Reference, b.Reference))
	},
}

// listDocumentRows handles GET /api/v1/admin/catalog/documents/list.
//
// @Summary      List API descriptions
// @Description  Returns a page of the OpenAPI files and GraphQL schemas the scan keeps, without their content: the connection and whether it still exists, whether the last scan still found the file, the format it was made from when that is another one, and the API catalog that holds the original.
// @Tags         Catalog
// @Produce      json
// @Param        q             query  string  false  "Words to find in the file, the connection and the format"
// @Param        f.connection  query  string  false  "Connection as kind/name; repeatable"
// @Param        f.format      query  string  false  "openapi_yaml, openapi_json or graphql; repeatable"
// @Param        f.state       query  string  false  "read, missing or connection_deleted; repeatable"
// @Param        sort          query  string  false  "name (of the file), connection, size, changes or changed"
// @Param        page          query  int     false  "Page, from 1"
// @Param        per_page      query  int     false  "Page size (default 50, at most 200)"
// @Success      200  {object}  DocumentPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/documents/list [get]
func (h *handler) listDocumentRows(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, documentRows.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	docs, err := h.cfg.Documents.ListDocuments(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading schema documents failed")
		return
	}
	known, err := h.cfg.Known(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the connections failed")
		return
	}
	rows := make([]DocumentRow, 0, len(docs))
	for _, d := range docs {
		row := DocumentRow{SchemaDocument: d, Format: formatOf(d), State: documentRead, Changes: d.Version - 1}
		switch {
		case !slices.Contains(known, catalogscan.ConnectionName{Kind: d.ConnectionKind, Name: d.Connection}):
			row.State = documentDeleted
		case d.MissingSince != nil:
			row.State = documentMissing
		}
		rows = append(rows, row)
	}
	var out DocumentPage
	out.Items, out.Counts = documentRows.Of(rows, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func formatOf(d catalog.SchemaDocument) string {
	switch {
	case d.ConnectionKind == catalogscan.KindGraphQL:
		return "graphql"
	case d.MIMEType == contenttype.JSON:
		return "openapi_json"
	default:
		return "openapi_yaml"
	}
}
