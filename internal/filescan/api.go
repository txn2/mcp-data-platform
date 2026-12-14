package filescan

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const settingsPath = "/api/v1/admin/settings/file-scan"

// maxBody bounds a settings write.
const maxBody = 16 << 10

// maxStatusMessage bounds why a scanner is unreachable.
const maxStatusMessage = 300

// statusTimeout bounds the question whether the scanner answers, below the
// scan timeout, so the settings page does not wait for a scanner that is down.
const statusTimeout = 3 * time.Second

// Whether the scanner answers.
const (
	StatusNotSet      = "not_set"
	StatusAnswering   = "answering"
	StatusUnreachable = "unreachable"
)

// Response is what the settings routes answer.
type Response struct {
	Settings
	// Status is not_set, answering or unreachable, asked of the scanner for
	// this answer.
	Status string `json:"status" enums:"not_set,answering,unreachable" example:"answering"`
	// StatusMessage is why the scanner is unreachable.
	StatusMessage string     `json:"status_message" example:""`
	UpdatedBy     string     `json:"updated_by,omitempty" example:"admin@example.com"`
	UpdatedAt     *time.Time `json:"updated_at,omitempty"`
}

// RegisterSettings mounts the admin routes behind wrap. Without a wrap, or
// without a database to save in, it mounts none.
func RegisterSettings(mux *http.ServeMux, wrap func(http.Handler) http.Handler, s *Scanner, author func(*http.Request) string) {
	if wrap == nil || s == nil || s.store == nil {
		return
	}
	h := &handler{scanner: s, author: author}
	mux.Handle("GET "+settingsPath, wrap(http.HandlerFunc(h.get)))
	mux.Handle("PUT "+settingsPath, wrap(http.HandlerFunc(h.put)))
}

type handler struct {
	scanner *Scanner
	author  func(*http.Request) string
}

// get handles GET /api/v1/admin/settings/file-scan.
//
// @Summary      Get the file scanner settings
// @Description  Returns the address, timeout and size limit of the file scanner this deployment sends files to (#3032), and whether it answers now.
// @Tags         Settings
// @Produce      json
// @Success      200  {object}  filescan.Response
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/file-scan [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	out, err := h.scanner.describe(r.Context())
	if err != nil {
		slog.Error("file scan: reading the settings failed", "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, msgSettings)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// put handles PUT /api/v1/admin/settings/file-scan.
//
// @Summary      Set the file scanner settings
// @Description  Replaces the file scanner's settings. The address is a host and port where clamd listens; an empty one turns scanning off. A timeout_seconds or max_bytes of 0 is the default. The answer says whether the scanner answers.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        body  body  filescan.Settings  true  "The settings"
// @Success      200  {object}  filescan.Response
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/file-scan [put]
func (h *handler) put(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body is not a JSON object with address, timeout_seconds and max_bytes")
		return
	}
	err := h.scanner.save(r.Context(), in, h.author(r))
	if errors.Is(err, ErrInvalid) {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		slog.Error("file scan: saving the settings failed", "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "the file scanner's settings could not be saved")
		return
	}
	h.get(w, r)
}

// save checks and stores an administrator's settings.
func (s *Scanner) save(ctx context.Context, in Settings, author string) error {
	cfg := in.config()
	if err := cfg.check(); err != nil {
		return err
	}
	return s.store.Set(ctx, settingsOf(cfg), author) //nolint:wrapcheck // the section names the write
}

// describe is the settings in force and whether the scanner answers.
func (s *Scanner) describe(ctx context.Context) (Response, error) {
	cfg, saved, err := s.inForce(ctx)
	if err != nil {
		return Response{}, err
	}
	out := Response{Settings: settingsOf(cfg), Status: StatusNotSet, UpdatedBy: saved.UpdatedBy}
	if !saved.UpdatedAt.IsZero() {
		out.UpdatedAt = &saved.UpdatedAt
	}
	if cfg.Address == "" {
		return out, nil
	}
	out.Status = StatusAnswering
	ctx, cancel := context.WithTimeout(ctx, min(cfg.Timeout, statusTimeout))
	defer cancel()
	if err := ping(ctx, cfg.Address); err != nil {
		out.Status, out.StatusMessage = StatusUnreachable, unreachable(err)
	}
	return out, nil
}

// unreachable is why a ping failed, bounded for the page.
func unreachable(err error) string {
	msg := logsan.SanitizeForLog(err.Error())
	if len(msg) > maxStatusMessage {
		msg = msg[:maxStatusMessage]
	}
	return msg
}
