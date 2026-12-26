package resourcelimits

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Path is where the section is read and saved.
const Path = "/api/v1/admin/settings/resources"

// auditTool names a save in the audit log.
const auditTool = "resource_settings_set"

// errTotalTooSmall refuses an archive limit no file of the largest size fits.
var errTotalTooSmall = errors.New("all files together have to be at least as large as the largest file")

// maxBody bounds a save.
const maxBody = 4 << 10

// Limit is one limit as the settings page shows it.
type Limit struct {
	// Value is the limit in force, and Source where it comes from: settings,
	// config (the configuration file) or default.
	Value  int64  `json:"value" example:"209715200"`
	Source string `json:"source" enums:"settings,config,default" example:"config"`
	// UnsetValue and UnsetSource are what applies once the saved value is
	// cleared.
	UnsetValue  int64  `json:"unset_value" example:"209715200"`
	UnsetSource string `json:"unset_source" enums:"config,default" example:"config"`
	// Min and Max are the range a saved value may be in.
	Min int64 `json:"min" example:"1048576"`
	Max int64 `json:"max" example:"53687091200"`
	// ConfigKey is the configuration file's key, empty where it has none.
	ConfigKey string `json:"config_key,omitempty" example:"resources.managed.max_upload_bytes"`
}

// Response is what the routes answer: the limits as saved, 0 where not set
// here, and each one in force under its field's name.
type Response struct {
	Settings
	Limits map[string]Limit `json:"limits"`
	// DefaultZipMaxBytes is the limit in force when zip_max_bytes is 0.
	DefaultZipMaxBytes int64      `json:"default_zip_max_bytes" example:"10737418240"`
	UpdatedBy          string     `json:"updated_by,omitempty" example:"admin@example.com"`
	UpdatedAt          *time.Time `json:"updated_at,omitempty"`
}

// Deps are what the routes are mounted from.
type Deps struct {
	Limits *Limits
	// Wrap admits administrators only; nil mounts nothing.
	Wrap func(http.Handler) http.Handler
	// Author is who a request is from.
	Author func(*http.Request) string
	// Audit records each save; nil records none.
	Audit middleware.AuditLogger
}

// Mount mounts the administrator's routes. Without a wrap, or without a
// database to save in, it mounts none.
func Mount(mux *http.ServeMux, d Deps) {
	if d.Wrap == nil || d.Limits == nil || d.Limits.store == nil {
		return
	}
	h := &handler{Deps: d}
	mux.Handle("GET "+Path, d.Wrap(http.HandlerFunc(h.get)))
	mux.Handle("PUT "+Path, d.Wrap(http.HandlerFunc(h.put)))
}

type handler struct{ Deps }

// get handles GET /api/v1/admin/settings/resources.
//
// @Summary      Get the Resources settings
// @Description  Returns the limits on managed resources (#3153, #3572): the largest upload, the largest zip of a folder, and what one archive may extract to. A saved value of 0 is not set here; limits says, for each field, the value in force, whether it comes from these settings, the configuration file or the default, what applies once it is cleared, and the range it may be saved in.
// @Tags         Settings
// @Produce      json
// @Success      200  {object}  resourcelimits.Response
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/resources [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	saved, err := h.Limits.read(r.Context())
	if err != nil {
		reqlog.Failed(r, "resources settings: reading failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the Resources settings could not be read")
		return
	}
	out := Response{Settings: saved.Value, Limits: map[string]Limit{}, DefaultZipMaxBytes: DefaultZipMaxBytes, UpdatedBy: saved.UpdatedBy}
	for _, f := range fields {
		l := Limit{Min: f.min, Max: f.max, ConfigKey: f.configKey}
		l.Value, l.Source = f.inForce(saved.Value, h.Limits.cfg)
		l.UnsetValue, l.UnsetSource = f.unset(h.Limits.cfg)
		out.Limits[f.name] = l
	}
	if !saved.UpdatedAt.IsZero() {
		out.UpdatedAt = &saved.UpdatedAt
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// put handles PUT /api/v1/admin/settings/resources.
//
// @Summary      Set the Resources settings
// @Description  Saves limits on managed resources (#3153, #3572). A field left out keeps what is saved; 0 clears it, so the configuration file's value or the default applies. max_upload_bytes and extract_max_member_bytes are from 1 MiB to 50 GiB, zip_max_bytes and extract_max_total_bytes from 1 MiB to 1 TiB, and extract_max_members from 1 to 500,000. A request that names both extract_max_total_bytes and extract_max_member_bytes is refused when the first would be the smaller one in force (#3520); one that names either alone is saved, and the smaller limit decides. A save applies to the next request on every replica and is audited with the old and new values; an upload link already issued keeps its size.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        body  body  resourcelimits.Settings  true  "The limits"
// @Success      200  {object}  resourcelimits.Response
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/resources [put]
func (h *handler) put(w http.ResponseWriter, r *http.Request) {
	before, err := h.Limits.read(r.Context())
	if err != nil {
		reqlog.Failed(r, "resources settings: reading failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the Resources settings could not be read, so nothing was saved")
		return
	}
	// Decoding over the saved value keeps each field the body leaves out.
	next := before.Value
	var sent bytes.Buffer
	dec := json.NewDecoder(io.TeeReader(http.MaxBytesReader(w, r.Body, maxBody), &sent))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&next); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body is not a JSON object of the Resources limits, each a whole number")
		return
	}
	if err := next.check(h.Limits.cfg, namesBoth(sent.Bytes())); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	err = h.Limits.store.Set(r.Context(), next, h.Author(r))
	h.record(r, changes(before.Value, next), err)
	if err != nil {
		reqlog.Failed(r, "resources settings: saving failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the Resources settings could not be saved")
		return
	}
	h.get(w, r)
}

// namesBoth is whether a save names both limits on the size of what an archive
// holds. A caller that sets one of them alone need not know the other.
func namesBoth(body []byte) bool {
	var sent struct {
		Member *int64 `json:"extract_max_member_bytes"`
		Total  *int64 `json:"extract_max_total_bytes"`
	}
	// What was decoded before decodes here, and what follows it is not read.
	return json.NewDecoder(bytes.NewReader(body)).Decode(&sent) == nil && sent.Member != nil && sent.Total != nil
}

// check refuses a limit outside the range an administrator may save, and, when
// both are being set, an archive whose files together may be less than one of
// them (#3520).
func (s Settings) check(c Config, both bool) error {
	for _, f := range fields {
		if v := *f.saved(&s); v != 0 && (v < f.min || v > f.max) {
			return fmt.Errorf("the limit %s is 0 (not set here) or from %s to %s", f.name, f.words(f.min), f.words(f.max))
		}
	}
	if !both {
		return nil
	}
	now := c.Settings()
	for _, f := range fields {
		*f.saved(&now), _ = f.inForce(s, c)
	}
	if now.ExtractMaxTotalBytes < now.ExtractMaxMemberBytes {
		return errTotalTooSmall
	}
	return nil
}

// words is a value of the limit as a person reads it.
func (f field) words(v int64) string {
	if !f.count {
		return resource.DescribeUploadLimit(v)
	}
	const group, decimal = 1000, 10
	if v < group {
		return strconv.FormatInt(v, decimal)
	}
	return fmt.Sprintf("%d,%03d", v/group, v%group)
}

// changes are the limits a save changed, each with its old and new value.
func changes(before, after Settings) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		if from, to := *f.saved(&before), *f.saved(&after); from != to {
			out[f.name] = map[string]any{"from": from, "to": to}
		}
	}
	return out
}

// record audits one save. A write that fails is logged and the save stands.
func (h *handler) record(r *http.Request, changed map[string]any, opErr error) {
	if h.Audit == nil {
		return
	}
	who := h.Author(r)
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: auditTool, ToolkitKind: "resources",
		Source: middleware.SourceAdmin, Transport: "http", EventKind: string(audit.EventTypeAdmin),
		Authorized: true, Success: opErr == nil, Parameters: changed, UserID: who, UserEmail: who,
	}
	if opErr != nil {
		ev.ErrorMessage = "the settings could not be saved"
	}
	if err := h.Audit.Log(context.WithoutCancel(r.Context()), ev); err != nil {
		slog.WarnContext(r.Context(), "resources settings: audit failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}
