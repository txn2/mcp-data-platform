package webhookapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// The names changes are audited under: a re-read (#3096), and what is done to a
// source (#3490).
const (
	rereadTool = "webhook_reread"
	createTool = "webhook_source_create"
	updateTool = "webhook_source_update"
	deleteTool = "webhook_source_delete"
)

// RereadInput is the body of a re-read: the folder, one of those the source
// reads, and the day read from.
type RereadInput struct {
	Folder string `json:"folder" example:"INBOX"`
	// Since is the day read from: YYYY-MM-DD, or an RFC 3339 time whose UTC
	// day is read from. At most 365 days back.
	Since string `json:"since" example:"2026-12-01"`
}

// errSince refuses a since that is not a day.
const errSince = "since is a day, YYYY-MM-DD (or an RFC 3339 time), within the last 365 days"

// dayOf reads since as a day.
func dayOf(since string) (time.Time, bool) {
	if d, err := time.Parse(time.DateOnly, since); err == nil {
		return d, true
	}
	if t, err := time.Parse(time.RFC3339, since); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

// reread handles POST /api/v1/admin/webhooks/sources/{name}/reread.
//
// @Summary      Re-read a mailbox source's folder from a day
// @Description  Reads one folder of an imap source again, its messages since the day named, under the source's rules as they are now (allow_senders, sender authentication, the size limits), and files the ones they allow; a message whose event is already stored is skipped, and the folder's watermark is left where it is (#3096). It runs in the background, one per source at a time, holding the source's poll lock, at most 365 days back and at most 10,000 messages; the answer is the re-read as recorded (state waiting), and the source's detail (`reread`) shows its state and its counts by reason as it goes. The mailbox's sign-in is used on the server and never appears in the request, the answer, the audit row or a log line. Audited as webhook_reread with the source, folder and day.
// @Tags         Webhooks
// @Accept       json
// @Produce      json
// @Param        name  path  string       true  "Source name"
// @Param        body  body  RereadInput  true  "The folder and the day"
// @Success      202  {object}  whimap.Reread
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name}/reread [post]
func (h *handler) reread(w http.ResponseWriter, r *http.Request) {
	var in RereadInput
	if err := decodeAs(w, r, &in, "re-read"); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	since, ok := dayOf(in.Since)
	if !ok {
		httpjson.WriteError(w, http.StatusBadRequest, errSince)
		return
	}
	name := r.PathValue(nameParam)
	rr, err := h.cfg.Service.Reread(r.Context(), name, whadmin.RereadRequest{
		Folder: in.Folder, Since: since, By: h.cfg.Author(r),
	})
	h.record(r, rereadTool, map[string]any{fieldSource: name, "folder": in.Folder, "since": in.Since}, err)
	if errors.Is(err, whadmin.ErrRereadRunning) {
		httpjson.WriteError(w, http.StatusConflict, h.running(r, name))
		return
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusAccepted, rr)
}

// running is the refusal of a re-read while another is under way, naming its
// folder.
func (h *handler) running(r *http.Request, name string) string {
	folder := "this source"
	if latest, err := h.cfg.Service.LatestReread(r.Context(), name); err == nil && latest != nil {
		folder = latest.Folder
	}
	return fmt.Sprintf("A re-read of %s is already running. Wait for it to finish.", folder)
}

// record keeps what was asked of a source, by whom, and whether it was done.
// Nothing of a sign-in or of a message is in params.
func (h *handler) record(r *http.Request, tool string, params map[string]any, opErr error) {
	if h.cfg.Audit == nil {
		return
	}
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: tool, ToolkitKind: "webhooks",
		Source: "admin", Transport: "http", EventKind: string(audit.EventTypeAdmin),
		Authorized: true, Success: opErr == nil,
		Parameters: params,
	}
	if who := h.cfg.Author(r); who != "" {
		ev.UserID = who
		if strings.Contains(who, "@") {
			ev.UserEmail = who
		}
	}
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := h.cfg.Audit.Log(r.Context(), ev); err != nil {
		slog.Warn("webhooks: auditing a change failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}
