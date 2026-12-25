package auditapi

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	// exportCap is the most events one export saves.
	exportCap = 10_000
	// exportCountTimeout bounds the exact count of what matches. Past it the
	// file says "more than 10,000" instead: on tens of millions of rows an
	// exact count of a wide filter reads them all (#2272).
	exportCountTimeout = 10 * time.Second

	paramFormat  = "format"
	paramSuccess = "success"
	formatCSV    = "csv"
	formatJSON   = "json"

	// exportTool is what an export is recorded as.
	exportTool = "audit.export_events"

	readingEvents = "reading the events: %w"
)

// exportParams are the query parameters the export reads: the list's filters,
// without its page and its order.
var exportParams = []string{
	colConnection, paramEndTime, colEventKind, paramFormat, "search", "session_id",
	colSource, paramStartTime, paramSuccess, colToolName, colToolkitKind, colUserID,
}

// csvColumns are the file's columns.
var csvColumns = []string{
	"timestamp", colUserID, colToolName, colToolkitKind, colSource, colConnection,
	"duration_ms", paramSuccess, "enrichment_applied", "purpose", "error_message",
}

// eachReader is a store that hands over its matching events one at a time.
// The platform's PostgreSQL store is one; from another the events are read
// into memory first.
type eachReader interface {
	Each(ctx context.Context, filter audit.QueryFilter, fn func(*audit.Event) error) error
}

// auditExport is the JSON file an export saves.
type auditExport struct {
	Events []audit.Event `json:"events"`
	// Saved is how many events the file holds and Matching how many match.
	Saved    int `json:"saved" example:"10000"`
	Matching int `json:"matching" example:"24790"`
	// MatchingCapped says Matching was not counted past 10,000.
	MatchingCapped bool `json:"matching_capped,omitempty" example:"false"`
	// Note says what the file leaves out, when it leaves anything out.
	Note string `json:"note,omitempty" example:"The newest 10,000 of 24,790 matching events, back to 2026-12-01T09:30:00Z."`
}

// extent is how much of what matches one export saves.
type extent struct {
	saved, matching int
	capped          bool
	// oldest is the last event saved, set when more match than are saved.
	oldest time.Time
}

func (e extent) partial() bool { return e.capped || e.matching > e.saved }

// note says what the file leaves out, "" when it holds every match.
func (e extent) note() string {
	if !e.partial() {
		return ""
	}
	of := thousands(e.matching)
	if e.capped {
		of = "more than " + of
	}
	return fmt.Sprintf("The newest %s of %s matching events, back to %s.", thousands(e.saved), of, e.oldest.UTC().Format(time.RFC3339))
}

// groupOf is how many digits stand between two commas.
const groupOf = 3

// thousands is n with a comma between its thousands.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - groupOf; i > 0; i -= groupOf {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// exportAuditEvents handles GET /api/v1/admin/audit/events/export.
//
// @Summary      Export audit events
// @Description  Saves the events that match the filters as a file, newest first, at most 10,000. When more match, the file's last line (CSV) or its note (JSON) says how many and how far back the file goes; narrow start_time and end_time to save the rest. X-Matching-Events, X-Matching-Events-Capped, X-Saved-Events and X-Oldest-Event carry the same on the response. A CSV cell a spreadsheet would read as a formula starts with an apostrophe. The export is recorded in the audit log. A query parameter not listed here, or a value that cannot be read, answers 400.
// @Tags         Audit
// @Produce      json
// @Produce      text/csv
// @Param        format        query  string  false  "csv or json (default: csv)"
// @Param        user_id       query  string  false  "Filter by user ID"
// @Param        tool_name     query  string  false  "Filter by tool name"
// @Param        toolkit_kind  query  string  false  "Filter by toolkit kind (e.g. api, trino, s3, memory)"
// @Param        connection    query  string  false  "Filter by connection, by its exact name"
// @Param        source        query  string  false  "Filter by event source (e.g. mcp)"
// @Param        event_kind    query  string  false  "Filter by event kind: admin, mcp_tool_call, apigateway_invoke, prompt_serve, resource_read, resource_move, resource_delete, script_run, endpoint_request, form_decrypt. GET /admin/audit/events/filters returns the kinds present in the data."
// @Param        session_id    query  string  false  "Filter by MCP session ID"
// @Param        success       query  boolean false  "Filter by success/failure"
// @Param        api_key       query  string  false  "Calls made with this API key, by its exact name"
// @Param        secret        query  string  false  "Calls that sent this stored secret, by its exact name"
// @Param        search        query  string  false  "Events with this text, in any case, in their user ID, tool name, toolkit kind, connection, persona, error message or purpose"
// @Param        start_time    query  string  false  "Events after this time (RFC 3339)"
// @Param        end_time      query  string  false  "Events before this time (RFC 3339)"
// @Success      200  {object}  auditExport
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/audit/events/export [get]
func (h *handler) exportAuditEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !accepts(w, q, exportParams) {
		return
	}
	format, filter, err := exportRequest(q, time.Now())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	ext, err := h.extentOf(r.Context(), filter)
	if err != nil {
		reqlog.Failed(r, "audit export: counting", err)
		h.recordExport(r, &exportFile{format: format, ext: ext}, err)
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to export audit events")
		return
	}
	filter.Limit = ext.saved
	h.write(r, &exportFile{w: w, format: format, ext: ext}, filter)
}

// rfc3339Wanted follows the name of a time that could not be read.
const rfc3339Wanted = " is an RFC 3339 time, such as 2026-12-01T00:00:00Z"

// exportRequest is what q asks to save. The period ends at now, so events
// recorded while the file is written do not move what it holds.
func exportRequest(q url.Values, now time.Time) (format string, f audit.QueryFilter, err error) {
	format = cmp.Or(q.Get(paramFormat), formatCSV)
	f = eventFilter(q)
	switch {
	case format != formatCSV && format != formatJSON:
		return "", f, errors.New("format is csv or json")
	case q.Get(paramStartTime) != "" && f.StartTime == nil:
		return "", f, errors.New(paramStartTime + rfc3339Wanted)
	case q.Get(paramEndTime) != "" && f.EndTime == nil:
		return "", f, errors.New(paramEndTime + rfc3339Wanted)
	case q.Get(paramSuccess) != "" && f.Success == nil:
		return "", f, errors.New("success is true or false")
	}
	f.EndTime = noLater(f.EndTime, now)
	return format, f, nil
}

// noLater is end, or now when it is later or there is none.
func noLater(end *time.Time, now time.Time) *time.Time {
	if end == nil || end.After(now) {
		return &now
	}
	return end
}

// extentOf counts what f matches and finds how far back the file goes.
func (h *handler) extentOf(ctx context.Context, f audit.QueryFilter) (extent, error) {
	matching, capped, err := h.countForExport(ctx, f)
	if err != nil {
		return extent{}, err
	}
	e := extent{saved: min(matching, exportCap), matching: matching, capped: capped}
	if !e.partial() {
		return e, nil
	}
	f.Limit, f.Offset = 1, exportCap-1
	last, err := h.cfg.Events.Query(ctx, f)
	if err != nil {
		return e, fmt.Errorf("reading the oldest event to save: %w", err)
	}
	if len(last) > 0 {
		e.oldest = last[0].Timestamp
	}
	return e, nil
}

// countForExport counts every match, or as far as the list counts when the
// whole count fails or takes too long.
func (h *handler) countForExport(ctx context.Context, f audit.QueryFilter) (n int, capped bool, err error) {
	bounded, cancel := context.WithTimeout(ctx, exportCountTimeout)
	defer cancel()
	if n, err = h.cfg.Events.Count(bounded, f); err == nil {
		return n, false, nil
	}
	return h.countEvents(ctx, f)
}

// each hands fn the events f matches, newest first.
func (h *handler) each(ctx context.Context, f audit.QueryFilter, fn func(*audit.Event) error) error {
	if er, ok := h.cfg.Events.(eachReader); ok {
		if err := er.Each(ctx, f, fn); err != nil {
			return fmt.Errorf(readingEvents, err)
		}
		return nil
	}
	events, err := h.cfg.Events.Query(ctx, f)
	if err != nil {
		return fmt.Errorf(readingEvents, err)
	}
	for i := range events {
		if err := fn(&events[i]); err != nil {
			return err
		}
	}
	return nil
}

// exportFile writes the file. Nothing is sent before the first event, so a
// read that fails at once is still answered with an error.
type exportFile struct {
	w       http.ResponseWriter
	csv     *csv.Writer
	format  string
	ext     extent
	started bool
	written int
}

func (f *exportFile) start() error {
	if f.started {
		return nil
	}
	f.started = true
	head := f.w.Header()
	mime := "text/csv; charset=utf-8"
	if f.format == formatJSON {
		mime = "application/json"
	}
	head.Set("Content-Type", mime)
	head.Set("Content-Disposition", `attachment; filename="audit-events.`+f.format+`"`)
	head.Set("Cache-Control", "no-store")
	head.Set("X-Matching-Events", strconv.Itoa(f.ext.matching))
	head.Set("X-Matching-Events-Capped", strconv.FormatBool(f.ext.capped))
	head.Set("X-Saved-Events", strconv.Itoa(f.ext.saved))
	if f.ext.partial() {
		head.Set("X-Oldest-Event", f.ext.oldest.UTC().Format(time.RFC3339))
	}
	f.w.WriteHeader(http.StatusOK)
	if f.format == formatJSON {
		return f.text(`{"events":[`)
	}
	f.csv = csv.NewWriter(f.w)
	return f.row(csvColumns)
}

func (f *exportFile) text(s string) error {
	if _, err := io.WriteString(f.w, s); err != nil {
		return fmt.Errorf("writing the export: %w", err)
	}
	return nil
}

func (f *exportFile) row(cells []string) error {
	if err := f.csv.Write(cells); err != nil {
		return fmt.Errorf("writing the export: %w", err)
	}
	return nil
}

// add writes one event.
func (f *exportFile) add(ev *audit.Event) error {
	if err := f.start(); err != nil {
		return err
	}
	f.written++
	if f.format == formatCSV {
		return f.row(csvRow(ev))
	}
	// An event names the API key and the secrets of its call and holds none of
	// them (audit.Event), so all of it may be in the file.
	b, err := json.Marshal(any(ev))
	if err != nil {
		return fmt.Errorf("encoding an event: %w", err)
	}
	sep := ",\n"
	if f.written == 1 {
		sep = "\n"
	}
	return f.text(sep + string(b))
}

// finish ends the file with what it leaves out, when it leaves anything out.
func (f *exportFile) finish() error {
	if err := f.start(); err != nil {
		return err
	}
	if f.format == formatJSON {
		tail, err := json.Marshal(struct {
			Saved    int    `json:"saved"`
			Matching int    `json:"matching"`
			Capped   bool   `json:"matching_capped,omitempty"`
			Note     string `json:"note,omitempty"`
		}{f.written, f.ext.matching, f.ext.capped, f.ext.note()})
		if err != nil {
			return fmt.Errorf("encoding the export: %w", err)
		}
		return f.text("\n]," + string(tail[1:]) + "\n")
	}
	if note := f.ext.note(); note != "" {
		last := make([]string, len(csvColumns))
		last[0] = note
		if err := f.row(last); err != nil {
			return err
		}
	}
	f.csv.Flush()
	if err := f.csv.Error(); err != nil {
		return fmt.Errorf("writing the export: %w", err)
	}
	return nil
}

func csvRow(ev *audit.Event) []string {
	return []string{
		ev.Timestamp.UTC().Format(time.RFC3339Nano),
		csvcell.Text(ev.UserID), csvcell.Text(ev.ToolName), csvcell.Text(ev.ToolkitKind),
		csvcell.Text(ev.Source), csvcell.Text(ev.Connection),
		fmt.Sprint(ev.DurationMS), strconv.FormatBool(ev.Success), strconv.FormatBool(ev.EnrichmentApplied),
		csvcell.Text(ev.Purpose), csvcell.Text(ev.ErrorMessage),
	}
}

// recordExport writes the audit row of one export: who saved which events.
// It is written even when the reader left before the file was whole.
func (h *handler) recordExport(r *http.Request, file *exportFile, opErr error) {
	if h.cfg.Audit == nil {
		return
	}
	q := r.URL.Query()
	params := map[string]any{paramFormat: file.format, "saved": file.written, "matching": file.ext.matching}
	for _, name := range exportParams {
		if v := q.Get(name); v != "" && name != paramFormat {
			params[name] = v
		}
	}
	for name, v := range q {
		if name == "q" || strings.HasPrefix(name, "f.") {
			params[name] = strings.Join(v, ", ")
		}
	}
	actor := ""
	if h.cfg.Author != nil {
		actor = h.cfg.Author(r)
	}
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: exportTool, ToolkitKind: "admin",
		Source: "admin", Transport: "http", EventKind: string(audit.EventTypeAdmin),
		Authorized: true, Success: opErr == nil, UserID: actor, UserEmail: actor, Parameters: params,
	}
	if opErr != nil {
		ev.ErrorMessage = "the export failed"
	}
	if err := h.cfg.Audit.Log(context.WithoutCancel(r.Context()), ev); err != nil {
		reqlog.Failed(r, "audit export: recording it", err)
	}
}
