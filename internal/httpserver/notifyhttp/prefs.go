// Package notifyhttp serves the self-scoped notification-preference REST
// endpoints the portal settings page calls.
//
// It registers onto the portal's authenticated mux through a registrar hook
// (the catalogapi pattern) rather than owning a server of its own, and it is
// server-side self-scoped: the authenticated caller's email is the only key it
// ever reads or writes.
package notifyhttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"

	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

// logKeyError is the structured-logging key for an error value.
const logKeyError = "error"

// PrefsAPI serves the preference endpoints. The composition root supplies
// UserEmail to resolve the authenticated caller.
type PrefsAPI struct {
	Store notification.PrefsStore
	// Settings backs the delivery_available signal. Optional: when unset the
	// field stays true, so a wiring gap never tells users a working feature
	// is unavailable. Only the derived boolean is exposed -- no SMTP host,
	// credential, or sender value reaches this non-admin response.
	Settings smtp.SettingsStore
	// UserEmail resolves the authenticated user's email from the request,
	// returning "" when unauthenticated.
	UserEmail func(*http.Request) string
	// InboxRetention is how long the Inbox keeps a notification, said on
	// the settings page.
	InboxRetention time.Duration
	// Daily is when the daily email goes out.
	Daily notification.DailyAt
}

// PrefsResponse is the user-facing preferences shape.
type PrefsResponse struct {
	// Categories maps each category a person chooses email for to
	// immediate, daily or off (#2906). Account is not among them: it is
	// always emailed.
	Categories map[string]string `json:"categories"`
	// DeliveryAvailable reports whether the platform currently has an SMTP
	// path that could deliver these notifications. False means nothing is
	// emailed, and every notification still reaches the Inbox.
	DeliveryAvailable bool `json:"delivery_available"`
	// InboxRetentionDays is how long the Inbox keeps a notification,
	// whatever is emailed.
	InboxRetentionDays int `json:"inbox_retention_days"`
	// DailyAt is when the next daily email goes out. The hour of the day is
	// one for the whole portal, so the page shows it in the reader's time.
	DailyAt time.Time `json:"daily_at"`
}

// PrefsRequest is the body for updating the caller's preferences. A category
// it does not name is left unchanged.
type PrefsRequest struct {
	// Categories maps a category to immediate, daily or off.
	Categories map[string]string `json:"categories"`
}

// Register mounts the preference endpoints on mux.
func (a *PrefsAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/portal/notification-prefs", a.getPrefs)
	mux.HandleFunc("PUT /api/v1/portal/notification-prefs", a.putPrefs)
}

// getPrefs handles GET /api/v1/portal/notification-prefs.
//
// @Summary      Get my notification preferences
// @Description  Returns the calling user's email preferences, one of immediate, daily or off for each category. Users with no stored preferences get immediate for every category. Every notification reaches the Inbox whatever these say; they decide only email.
// @Tags         Notifications
// @Produce      json
// @Success      200  {object}  PrefsResponse
// @Failure      401  {object}  map[string]string
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/notification-prefs [get]
func (a *PrefsAPI) getPrefs(w http.ResponseWriter, r *http.Request) {
	email := a.callerEmail(w, r)
	if email == "" {
		return
	}
	prefs, err := a.Store.Get(r.Context(), email)
	if err != nil {
		writePrefsError(w, http.StatusInternalServerError, "reading notification preferences failed")
		return
	}
	writePrefsJSON(w, a.prefsResponse(r.Context(), prefs))
}

// putPrefs handles PUT /api/v1/portal/notification-prefs.
//
// @Summary      Update my notification preferences
// @Description  Sets the calling user's email preference for each category named in categories (immediate, daily or off); a category not named is left unchanged. Account email is always sent and has no setting. Server-side self-scope: only the caller's own preferences are ever written.
// @Tags         Notifications
// @Accept       json
// @Produce      json
// @Param        request  body  PrefsRequest  true  "Preference changes"
// @Success      200  {object}  PrefsResponse
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/notification-prefs [put]
func (a *PrefsAPI) putPrefs(w http.ResponseWriter, r *http.Request) {
	email := a.callerEmail(w, r)
	if email == "" {
		return
	}
	var req PrefsRequest
	if err := httpjson.DecodeBody(w, r, &req, httpjson.MaxBody); err != nil {
		writePrefsError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	update := notification.PrefsUpdate(req)
	if err := update.Validate(); err != nil {
		writePrefsError(w, http.StatusBadRequest, err.Error())
		return
	}
	prefs, err := a.Store.Set(r.Context(), email, update)
	if err != nil {
		writePrefsError(w, http.StatusInternalServerError, "storing notification preferences failed")
		return
	}
	writePrefsJSON(w, a.prefsResponse(r.Context(), prefs))
}

// deliveryAvailable reports whether a queued notification currently has a
// path to a mailbox: SMTP configured, enabled, and pointed at a host. A read
// failure reports available -- a transient store error must not tell users a
// configured feature is off.
func (a *PrefsAPI) deliveryAvailable(ctx context.Context) bool {
	if a.Settings == nil {
		return true
	}
	settings, err := a.Settings.Get(ctx)
	if errors.Is(err, smtp.ErrNotFound) {
		return false
	}
	if err != nil {
		slog.WarnContext(ctx, "notification: reading smtp settings for delivery signal failed", logKeyError, err)
		return true
	}
	return settings != nil && settings.Enabled && settings.Host != ""
}

// callerEmail resolves the authenticated caller, writing a 401 when absent.
func (a *PrefsAPI) callerEmail(w http.ResponseWriter, r *http.Request) string {
	email := ""
	if a.UserEmail != nil {
		// Same normalization the queue keys rows by, so a caller whose
		// identity carries a display name reads and writes the row their
		// notifications are addressed to.
		email = notification.NormalizeAddress(a.UserEmail(r))
	}
	if email == "" {
		writePrefsError(w, http.StatusUnauthorized, "authentication required")
	}
	return email
}

// prefsResponse maps store preferences to the API shape.
func (a *PrefsAPI) prefsResponse(ctx context.Context, p notification.Prefs) PrefsResponse {
	return PrefsResponse{
		Categories:         p.Normalized().Categories,
		DeliveryAvailable:  a.deliveryAvailable(ctx),
		InboxRetentionDays: int(a.InboxRetention / (24 * time.Hour)),
		DailyAt:            a.Daily.Next(time.Now()),
	}
}

func writePrefsJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = wirejson.Encode(w, v)
}

func writePrefsError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = wirejson.Encode(w, map[string]string{"error": msg})
}
