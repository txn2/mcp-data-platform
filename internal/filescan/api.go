package filescan

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const settingsPath = "/api/v1/admin/settings/file-scan"

// maxBody bounds a settings write.
const maxBody = 16 << 10

// statusTimeout bounds the question whether the scanner answers, below the
// scan timeout, so the settings page does not wait for a scanner that is down.
const statusTimeout = 3 * time.Second

// Whether the scanner answers.
const (
	StatusNotSet      = "not_set"
	StatusAnswering   = "answering"
	StatusUnreachable = "unreachable"
	// StatusOff is a scanner with an address that nothing is sent to.
	StatusOff = "off"
)

// Response is what the settings routes answer.
type Response struct {
	Settings
	// Status is not_set, off, answering or unreachable, asked of the scanner for
	// this answer.
	Status string `json:"status" enums:"not_set,off,answering,unreachable" example:"answering"`
	// StatusMessage is why the scanner is unreachable, in a sentence, and
	// StatusKind which of the reasons it is.
	StatusMessage string     `json:"status_message" example:"Nothing answers at this address and port."`
	StatusKind    FailKind   `json:"status_kind,omitempty" enums:"no_name,refused,too_long,not_a_scanner,other" example:"refused"`
	UpdatedBy     string     `json:"updated_by,omitempty" example:"admin@example.com"`
	UpdatedAt     *time.Time `json:"updated_at,omitempty"`
}

// RegisterSettings mounts the admin routes behind wrap. Without a wrap, or
// without a database to save in, it mounts none.
func RegisterSettings(mux *http.ServeMux, wrap func(http.Handler) http.Handler, s *Scanner, author func(*http.Request) string, trail adminchange.Trail) {
	if wrap == nil || s == nil || s.store == nil {
		return
	}
	h := &handler{scanner: s, author: author, trail: trail}
	mux.Handle("POST "+settingsPath+"/test", wrap(http.HandlerFunc(h.test)))
	mux.Handle("GET "+settingsPath, wrap(http.HandlerFunc(h.get)))
	mux.Handle("PUT "+settingsPath, wrap(http.HandlerFunc(h.put)))
}

type handler struct {
	scanner *Scanner
	author  func(*http.Request) string
	trail   adminchange.Trail
}

// TestInput is the scanner to ask.
type TestInput struct {
	Address string `json:"address" example:"clamd:3310"`
	// TimeoutSeconds is how long to wait for it, 5 seconds at most; 0 is the
	// default.
	TimeoutSeconds int `json:"timeout_seconds" example:"15"`
}

// TestResult is whether it answered.
type TestResult struct {
	Answers bool `json:"answers"`
	// Reason is why it did not, in a sentence, and Kind which of the reasons
	// it is.
	Reason string   `json:"reason,omitempty" example:"There is no computer with this name."`
	Kind   FailKind `json:"kind,omitempty" enums:"no_name,refused,too_long,not_a_scanner,other" example:"no_name"`
}

// test handles POST /api/v1/admin/settings/file-scan/test.
//
// @Summary      Ask a file scanner whether it answers
// @Description  Connects to the address as a scan would and asks the scanner whether it answers, before the address is saved (#3524). When it does not, kind and reason say why. No file is sent and nothing is saved; the test is in the audit log.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        body  body  filescan.TestInput  true  "The scanner"
// @Success      200  {object}  filescan.TestResult
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/file-scan/test [post]
func (h *handler) test(w http.ResponseWriter, r *http.Request) {
	var in TestInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request body is not valid JSON.")
		return
	}
	cfg := Settings{Address: in.Address, TimeoutSeconds: in.TimeoutSeconds}.config()
	if err := cfg.check(); err != nil || cfg.Address == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "The address needs a name and a port, such as clamd:3310, and the wait can be from 1 second to 1 minute.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), min(cfg.Timeout, statusTimeout))
	defer cancel()
	err := ping(ctx, cfg.Address)
	h.trail.Record(r.Context(), h.author(r), "file_scanner_test", map[string]any{"address": cfg.Address, "answers": err == nil}, nil)
	out := TestResult{Answers: err == nil}
	if err != nil {
		out.Kind, out.Reason = unreachable(r.Context(), err)
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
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
// @Description  Replaces the file scanner's settings. The address is a host and port where clamd listens; enabled false keeps it and scans nothing, and so does an empty address. A timeout_seconds or max_bytes of 0 is the default. The answer says whether the scanner answers.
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
	return s.store.Set(ctx, settingsOf(cfg), author)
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
	if cfg.off {
		out.Status = StatusOff
		return out, nil
	}
	out.Status = StatusAnswering
	ctx, cancel := context.WithTimeout(ctx, min(cfg.Timeout, statusTimeout))
	defer cancel()
	if err := ping(ctx, cfg.Address); err != nil {
		out.Status = StatusUnreachable
		out.StatusKind, out.StatusMessage = unreachable(ctx, err)
	}
	return out, nil
}

// unreachable is why a ping failed, for the page. The error is logged.
func unreachable(ctx context.Context, err error) (kind FailKind, message string) {
	kind = failOf(err)
	slog.WarnContext(ctx, "file scan: the scanner did not answer", "kind", kind, "error", logsan.SanitizeForLog(err.Error()))
	return kind, kind.Sentence()
}
