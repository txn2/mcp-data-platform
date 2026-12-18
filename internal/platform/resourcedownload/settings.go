package resourcedownload

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/reqlog"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
)

// The Resources section of Admin > Settings (#3153): how large a zip of a
// whole folder may be. A folder's link holds every file under it at any
// count, so it is bounded by bytes; a zip of files named one by one keeps
// MaxZipFiles.

// SettingsSection is the platform_settings section the settings are kept in.
const SettingsSection = "resources"

// DefaultZipMaxBytes is the largest zip when no administrator has set one.
const DefaultZipMaxBytes int64 = 10 << 30

// minZipMaxBytes is the smallest limit an administrator may set.
const minZipMaxBytes int64 = 1 << 20

// maxZipMaxBytes is the largest limit an administrator may set.
const maxZipMaxBytes int64 = 1 << 40

// resourcesSettingsPath is where the settings are read and written.
const resourcesSettingsPath = "/api/v1/admin/settings/resources"

// maxSettingsBody bounds a settings write.
const maxSettingsBody = 4 << 10

// ResourceSettings is the Resources section of Admin > Settings.
type ResourceSettings struct {
	// ZipMaxBytes is the largest a zip may be, in bytes: the files of a
	// folder's download link added up. 0 is the default, 10 GiB.
	ZipMaxBytes int64 `json:"zip_max_bytes" example:"10737418240"`
}

// SettingsResponse is what the settings routes answer.
type SettingsResponse struct {
	ResourceSettings
	// DefaultZipMaxBytes is the limit in force when zip_max_bytes is 0.
	DefaultZipMaxBytes int64      `json:"default_zip_max_bytes" example:"10737418240"`
	UpdatedBy          string     `json:"updated_by,omitempty" example:"admin@example.com"`
	UpdatedAt          *time.Time `json:"updated_at,omitempty"`
}

// errBadZipMax is a limit outside the range an administrator may set.
var errBadZipMax = fmt.Errorf("zip_max_bytes is 0 (the default, %s) or from %s to %s",
	FormatBytes(DefaultZipMaxBytes), FormatBytes(minZipMaxBytes), FormatBytes(maxZipMaxBytes))

// settingsStore reads and writes the saved settings.
type settingsStore interface {
	Get(ctx context.Context) (settingsjson.Stored[ResourceSettings], error)
	Set(ctx context.Context, v ResourceSettings, author string) error
}

// Settings is the Resources section as saved, read on each use so a save
// applies on every replica at once. A nil Settings is the defaults.
type Settings struct {
	store settingsStore
}

// NewSettings returns the section over db, nil without one.
func NewSettings(db *sql.DB) *Settings {
	if db == nil {
		return nil
	}
	return &Settings{store: settingsjson.New[ResourceSettings](db, SettingsSection)}
}

// read is the saved settings and who saved them; never written yet is the
// defaults.
func (s *Settings) read(ctx context.Context) (settingsjson.Stored[ResourceSettings], error) {
	if s == nil || s.store == nil {
		return settingsjson.Stored[ResourceSettings]{}, nil
	}
	saved, err := s.store.Get(ctx)
	if errors.Is(err, settingsjson.ErrNotFound) {
		return settingsjson.Stored[ResourceSettings]{}, nil
	}
	if err != nil {
		return settingsjson.Stored[ResourceSettings]{}, err //nolint:wrapcheck // the section names the read
	}
	return saved, nil
}

// ZipMaxBytes is the largest a zip may be. A settings read that fails is
// logged and answers the default, so a link is never refused by a lower
// limit than the deployment's.
func (s *Settings) ZipMaxBytes(ctx context.Context) int64 {
	saved, err := s.read(ctx)
	if err != nil {
		slog.WarnContext(ctx, "resources settings: reading the zip limit failed", logErr, logsan.SanitizeForLog(err.Error()))
		return DefaultZipMaxBytes
	}
	if saved.Value.ZipMaxBytes > 0 {
		return saved.Value.ZipMaxBytes
	}
	return DefaultZipMaxBytes
}

// check refuses a limit outside the range an administrator may set.
func (v ResourceSettings) check() error {
	if v.ZipMaxBytes == 0 || (v.ZipMaxBytes >= minZipMaxBytes && v.ZipMaxBytes <= maxZipMaxBytes) {
		return nil
	}
	return errBadZipMax
}

// RegisterSettings mounts the admin routes behind wrap. Without a wrap, or
// without a database to save in, it mounts none.
func RegisterSettings(mux *http.ServeMux, wrap func(http.Handler) http.Handler, s *Settings, author func(*http.Request) string) {
	if wrap == nil || s == nil {
		return
	}
	h := &settingsHandler{settings: s, author: author}
	mux.Handle("GET "+resourcesSettingsPath, wrap(http.HandlerFunc(h.get)))
	mux.Handle("PUT "+resourcesSettingsPath, wrap(http.HandlerFunc(h.put)))
}

type settingsHandler struct {
	settings *Settings
	author   func(*http.Request) string
}

// get handles GET /api/v1/admin/settings/resources.
//
// @Summary      Get the Resources settings
// @Description  Returns how large a zip download may be (#3153): a folder's Download or download link holds every file under it at any count, up to zip_max_bytes added up. 0 is the default, default_zip_max_bytes.
// @Tags         Settings
// @Produce      json
// @Success      200  {object}  resourcedownload.SettingsResponse
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/resources [get]
func (h *settingsHandler) get(w http.ResponseWriter, r *http.Request) {
	saved, err := h.settings.read(r.Context())
	if err != nil {
		reqlog.Failed(r, "resources settings: reading failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the Resources settings could not be read")
		return
	}
	out := SettingsResponse{ResourceSettings: saved.Value, DefaultZipMaxBytes: DefaultZipMaxBytes, UpdatedBy: saved.UpdatedBy}
	if !saved.UpdatedAt.IsZero() {
		out.UpdatedAt = &saved.UpdatedAt
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// put handles PUT /api/v1/admin/settings/resources.
//
// @Summary      Set the Resources settings
// @Description  Replaces how large a zip download may be (#3153). zip_max_bytes is 0 for the default (10 GiB) or from 1 MiB to 1 TiB. It applies to the next link on every replica.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        body  body  resourcedownload.ResourceSettings  true  "The settings"
// @Success      200  {object}  resourcedownload.SettingsResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/resources [put]
func (h *settingsHandler) put(w http.ResponseWriter, r *http.Request) {
	var in ResourceSettings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSettingsBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body is not a JSON object with zip_max_bytes")
		return
	}
	if err := in.check(); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.settings.store.Set(r.Context(), in, h.author(r)); err != nil {
		reqlog.Failed(r, "resources settings: saving failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the Resources settings could not be saved")
		return
	}
	h.get(w, r)
}

// FormatBytes is n as a person reads a size: "14.8 GB", "512 MB", "900 KB".
// Units are powers of 1,024, named as the portal names them.
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d bytes", n)
	}
	// From wholeFrom on a size is written without a decimal.
	const wholeFrom = 100
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n) / unit
	i := 0
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	if v >= wholeFrom || v == float64(int64(v)) {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
