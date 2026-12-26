package webhooklistapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// The names the changes are kept under in the audit log.
const (
	toolEnabled = "webhook_source_enabled"
	toolSilence = "webhook_source_silence"
	toolRemind  = "webhook_password_reminder"
	toolStop    = "webhook_reread_stop"
)

// After how long people can be told that a source is silent.
const (
	minSilence = 5
	maxSilence = 90 * 24 * 60
)

const maxBody = 1 << 12

// waiting counts the rows in an outbox. A database that does not answer is
// said on the page, which shows the rest.
func (h *handler) waiting(ctx context.Context, src whsource.Source, out *Page) {
	ctx, cancel := context.WithTimeout(ctx, waitingTimeout)
	defer cancel()
	rows, ok, err := h.cfg.Service.Waiting(ctx, src)
	switch {
	case err != nil:
		slog.WarnContext(ctx, "webhooks: counting the waiting rows", "source", src.Name, "error", logsan.SanitizeForLog(err.Error()))
		out.WaitingError = "The number of waiting rows could not be loaded."
	case ok:
		out.Waiting = &rows
	}
}

// EnabledInput turns a source on or off.
type EnabledInput struct {
	Enabled *bool `json:"enabled" example:"false" validate:"required"`
}

// enabled handles PUT /api/v1/admin/webhooks/sources/{name}/enabled.
//
// @Summary      Turn a webhook source on or off
// @Description  Turns a source on or off and leaves its settings as they are (#3490). Turning one on opens its mailbox or reads its database first, and refuses when that fails; turning one off always works and ends a re-read of its mailbox. Nothing is deleted. Answers the source as the list shows it, with its new version; the same call with the other value undoes it. Audited as webhook_source_enabled.
// @Tags         Webhooks
// @Accept       json
// @Produce      json
// @Param        name  path  string        true  "Source name"
// @Param        body  body  EnabledInput  true  "On or off"
// @Success      200  {object}  Item
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name}/enabled [put]
func (h *handler) enabled(w http.ResponseWriter, r *http.Request) {
	var in EnabledInput
	if !decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		httpjson.WriteError(w, http.StatusBadRequest, "enabled is true or false")
		return
	}
	name := r.PathValue(paramName)
	_, err := h.cfg.Service.SetEnabled(r.Context(), name, *in.Enabled)
	h.record(r, toolEnabled, name, map[string]any{"enabled": *in.Enabled}, err)
	if err != nil {
		failed(w, r, "the source could not be turned on or off", err)
		return
	}
	h.answer(w, r, name)
}

// answer writes the source as the list shows it now.
func (h *handler) answer(w http.ResponseWriter, r *http.Request, name string) {
	if item, ok := h.again(w, r, name); ok {
		httpjson.WriteJSON(w, http.StatusOK, item)
	}
}

// again reads a source after a change of it, and answers when it cannot.
func (h *handler) again(w http.ResponseWriter, r *http.Request, name string) (Item, bool) {
	items, err := h.items(r.Context(), name)
	if err == nil && len(items) == 0 {
		err = whadmin.ErrNotFound
	}
	if err != nil {
		reqlog.Failed(r, "webhooks: a source could not be read after a change", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The change was saved, but the source could not be loaded. Reload the page.")
		return Item{}, false
	}
	return items[0], true
}

// SilenceInput is after how long people are told that a source is silent.
type SilenceInput struct {
	// Minutes is 5 to 129600 (90 days), 0 for never, and null for what holds
	// for every source without a time of its own.
	Minutes *int `json:"minutes" example:"60" extensions:"x-nullable"`
}

// SilenceAnswer is the source with the time it had before, for an undo.
type SilenceAnswer struct {
	Item
	// Before is what to send to undo the change.
	Before SilenceInput `json:"before"`
}

// silence handles PUT /api/v1/admin/webhooks/sources/{name}/silence.
//
// @Summary      Set when people are told that a source is silent
// @Description  Sets after how many minutes without an event the people of the webhook alerts are told that this source is silent (#3490): 5 to 129600 (90 days), 0 for never, or null for the time that holds for every source. A source that never received an event is not told of. The other levels of the source are kept. Answers the source as the list shows it, and in before what to send to undo the change. Audited as webhook_source_silence.
// @Tags         Webhooks
// @Accept       json
// @Produce      json
// @Param        name  path  string        true  "Source name"
// @Param        body  body  SilenceInput  true  "The minutes"
// @Success      200  {object}  SilenceAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name}/silence [put]
func (h *handler) silence(w http.ResponseWriter, r *http.Request) {
	var in SilenceInput
	if !decode(w, r, &in) {
		return
	}
	if m := in.Minutes; m != nil && *m != 0 && (*m < minSilence || *m > maxSilence) {
		httpjson.WriteError(w, http.StatusBadRequest, "Choose 5 minutes to 90 days, or 0 to turn the alert off.")
		return
	}
	name := r.PathValue(paramName)
	before, err := h.setSilence(r.Context(), name, in, h.cfg.Author(r))
	h.record(r, toolSilence, name, map[string]any{"minutes": in.Minutes}, err)
	if err != nil {
		failed(w, r, "the time could not be saved", err)
		return
	}
	if item, ok := h.again(w, r, name); ok {
		httpjson.WriteJSON(w, http.StatusOK, SilenceAnswer{Item: item, Before: before})
	}
}

func (h *handler) setSilence(ctx context.Context, name string, in SilenceInput, by string) (SilenceInput, error) {
	sources, err := h.cfg.Service.List(ctx)
	if err != nil {
		return SilenceInput{}, fmt.Errorf("reading the sources: %w", err)
	}
	if !holds(sources, name) {
		return SilenceInput{}, whadmin.ErrNotFound
	}
	before, err := whalert.ChangeSource(ctx, h.cfg.Rules, name, by, func(rules *whalert.SourceRules) { rules.SilentAfterMinutes = in.Minutes })
	if err != nil {
		return SilenceInput{}, fmt.Errorf("saving when people are told: %w", err)
	}
	return SilenceInput{Minutes: before.SilentAfterMinutes}, nil
}

func holds(sources []whsource.Source, name string) bool {
	for _, s := range sources {
		if s.Name == name {
			return true
		}
	}
	return false
}

// Reminded is who was reminded, and when.
type Reminded struct {
	To string    `json:"to" example:"lee@example.com"`
	At time.Time `json:"at"`
}

// remind handles POST /api/v1/admin/webhooks/sources/{name}/remind.
//
// @Summary      Remind the person who has a mailbox's password
// @Description  Sends the person a source waits for a message in the portal, and by email as they chose, with a link to where they enter the password (#3495). At most one an hour for each source, whoever asks; an earlier one answers 429. Audited as webhook_password_reminder.
// @Tags         Webhooks
// @Produce      json
// @Param        name  path  string  true  "Source name"
// @Success      200  {object}  Reminded
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      429  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name}/remind [post]
func (h *handler) remind(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(paramName)
	to, err := h.cfg.Service.Remind(r.Context(), name, h.cfg.Author(r))
	h.record(r, toolRemind, name, map[string]any{"to": to}, err)
	if err != nil {
		failed(w, r, "the reminder could not be sent", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Reminded{To: to, At: h.cfg.Now().UTC()})
}

// RereadCount is how many messages a re-read would read.
type RereadCount struct {
	Messages int `json:"messages" example:"1240"`
	// AtOnce is the most one re-read reads: the oldest ones first, and the
	// day to go on from is in its answer.
	AtOnce int `json:"at_once" example:"10000"`
}

// countReread handles GET /api/v1/admin/webhooks/sources/{name}/reread/count.
//
// @Summary      Count the messages a re-read would read
// @Description  Signs in to the mailbox and counts the messages of a folder from a day on (#3495). It reads none of them. More than at_once are read in several re-reads, the oldest first.
// @Tags         Webhooks
// @Produce      json
// @Param        name    path   string  true  "Source name"
// @Param        folder  query  string  true  "A folder the source reads"
// @Param        since   query  string  true  "A day of the last 365 days, YYYY-MM-DD"
// @Success      200  {object}  RereadCount
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name}/reread/count [get]
func (h *handler) countReread(w http.ResponseWriter, r *http.Request) {
	since, err := time.Parse(time.DateOnly, r.URL.Query().Get("since"))
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "since is a day, YYYY-MM-DD, within the last 365 days")
		return
	}
	n, err := h.cfg.Service.CountSince(r.Context(), r.PathValue(paramName), whadmin.RereadRequest{Folder: r.URL.Query().Get("folder"), Since: since})
	if err != nil {
		failed(w, r, "the messages could not be counted", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, RereadCount{Messages: n, AtOnce: whimap.MaxRereadMessages})
}

// stopReread handles POST /api/v1/admin/webhooks/sources/{name}/reread/stop.
//
// @Summary      Stop a re-read of a mailbox's folder
// @Description  Stops the re-read of a source that waits or runs (#3495). What it read stays. Its state becomes stopped within a few seconds. Answers 409 when none is under way. Audited as webhook_reread_stop.
// @Tags         Webhooks
// @Produce      json
// @Param        name  path  string  true  "Source name"
// @Success      200  {object}  whimap.Reread
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name}/reread/stop [post]
func (h *handler) stopReread(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(paramName)
	got, err := h.cfg.Service.StopReread(r.Context(), name)
	h.record(r, toolStop, name, map[string]any{"folder": got.Folder}, err)
	if err != nil {
		failed(w, r, "the re-read could not be stopped", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, got)
}

// NameAnswer is whether a source can have a name.
type NameAnswer struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty" example:"Another source has this name."`
	// Path is where it would be posted to, and Table what it would be
	// queried as.
	Path  string `json:"path,omitempty" example:"/hooks/new-orders"`
	Table string `json:"table,omitempty" example:"webhook_new_orders"`
}

// nameAvailable handles GET /api/v1/admin/webhooks/name-available.
//
// @Summary      Check the name of a new webhook source
// @Description  Says whether a new source can have a name, and why not (#3491): it is written wrong, another source has it, or, with connection, its table exists already. path and table are what it would get.
// @Tags         Webhooks
// @Produce      json
// @Param        name        query  string  true   "The name"
// @Param        connection  query  string  false  "The connection that is to keep its events"
// @Success      200  {object}  NameAnswer
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/name-available [get]
func (h *handler) nameAvailable(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get(paramName)
	why, err := h.cfg.Service.NameFree(r.Context(), name, r.URL.Query().Get("connection"))
	if err != nil {
		failed(w, r, "the name could not be checked", err)
		return
	}
	out := NameAnswer{Available: why == "", Reason: why}
	if out.Available {
		out.Path, out.Table = "/hooks/"+name, whsource.Source{Name: name}.TableName()
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// record keeps what was asked of a source, and by whom.
func (h *handler) record(r *http.Request, tool, source string, params map[string]any, err error) {
	params["source"] = source
	h.cfg.Trail.Record(r.Context(), h.cfg.Author(r), tool, params, err)
}

// failed answers err: a refusal in its own words, and anything else as said,
// with the cause in the log.
func failed(w http.ResponseWriter, r *http.Request, said string, err error) {
	switch {
	case basedon.Write(w, err):
	case errors.Is(err, whadmin.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, notFound)
	case errors.Is(err, whadmin.ErrRemindedAlready):
		httpjson.WriteError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, whimap.ErrNoReread):
		httpjson.WriteError(w, http.StatusConflict, whimap.ErrNoReread.Error())
	case errors.Is(err, whsource.ErrInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
	default:
		reqlog.Failed(r, "webhooks: "+said, err)
		httpjson.WriteError(w, http.StatusInternalServerError, strings.ToUpper(said[:1])+said[1:]+". Try again.")
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body cannot be read: "+err.Error())
		return false
	}
	return true
}
