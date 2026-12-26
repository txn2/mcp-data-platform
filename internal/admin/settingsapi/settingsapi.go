// Package settingsapi serves the /api/v1/admin/settings surface: the stored
// SMTP configuration (#631), the send-test action, the test recipient's
// notification opt-out status (#1022), the knowledge review-queue alert
// threshold (#803), the connection-revocation alert's escalation (#1694), and
// the notification channels a document is delivered to (#1720). It is a decomposition seam of pkg/admin (which sits at the
// package size budget): the parent registers it on the admin mux and injects
// the request-scoped helpers it shares with the other admin routes.
package settingsapi

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/notification/notifysend/mailfail"
	"github.com/txn2/mcp-data-platform/internal/platform/connalert"
	"github.com/txn2/mcp-data-platform/internal/platform/reviewalert"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptalert"
	"github.com/txn2/mcp-data-platform/internal/platform/storagecap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

// Config carries the stores and parent-owned helpers the routes need.
type Config struct {
	// Settings persists the admin SMTP configuration. nil disables every
	// route in this package.
	Settings smtp.SettingsStore
	// SendTest delivers a test email through the stored SMTP settings. nil
	// disables the test route.
	SendTest func(ctx context.Context, to string) error
	// Prefs reads per-address notification preferences so the test-send UI
	// can surface a target's opt-out state (#1022). nil disables the
	// recipient-status route.
	Prefs notification.PrefsStore
	// ReviewAlert persists the knowledge review-queue alert threshold
	// (#803). nil disables the review-queue-alert routes.
	ReviewAlert reviewalert.SettingsStore
	// ApprovalAlert persists the approvals queue alert (#2437).
	ApprovalAlert reviewalert.SettingsStore
	// ConnectionAlert persists the connection-revocation alert's escalation
	// window and recipients (#1694). nil disables the connection-alert
	// routes.
	ConnectionAlert connalert.SettingsStore
	// ScriptRunAlert persists the channels a failed scheduled run is posted
	// to (#1724). nil disables the script-run-alert routes.
	ScriptRunAlert scriptalert.SettingsStore
	// Storage persists the storage capacity settings and the channels its
	// alerts are posted to (#2148). nil disables the storage routes.
	Storage storagecap.SettingsStore
	// WebhookAlert persists the webhook receiver alerts' thresholds and
	// channels (#2149). nil disables the webhook-alert routes.
	WebhookAlert whalert.SettingsStore
	// Channels persists the operator's notification channels (#1720). nil
	// disables the channel routes.
	Channels notification.ChannelStore
	// Recipients checks each alert's people, personas and channels before
	// they are stored (#2909). nil checks channels against Channels and
	// refuses any persona.
	Recipients RecipientChecker
	// Directory answers the recipients control's preview: every persona
	// with how many people it reaches, and whether an address has an
	// account here (#2909). nil leaves the preview route unregistered.
	Directory RecipientDirectory
	// SendChannelTest delivers a test message through one channel's own
	// transport. nil disables the channel test route.
	SendChannelTest func(ctx context.Context, name string) error
	// ChannelActivity reads what one channel has done recently. nil
	// disables the channel status route.
	ChannelActivity func(ctx context.Context, name string) (notification.ChannelActivity, error)
	// ConnectionExists reports whether a live api toolkit serves a
	// connection, so a channel naming one that is gone is shown as
	// undeliverable rather than as configured. nil omits that warning.
	ConnectionExists func(ctx context.Context, name string) bool
	// Mutable reports database config mode; false swaps the write routes for
	// ReadOnly.
	Mutable bool
	// Author resolves the acting admin for audit columns.
	Author func(*http.Request) string
	// Decode is the parent's strict JSON body decoder (unknown fields
	// rejected, size-capped); its error text is safe to return as the
	// problem detail.
	Decode func(w http.ResponseWriter, r *http.Request, dst any) error
	// ReadOnly is the parent's 405 not-available-in-file-mode responder.
	ReadOnly http.HandlerFunc
}

// handler binds the routes to their dependencies.
type handler struct {
	cfg Config
}

// Register mounts the settings routes on mux. Reads need only the store;
// writes need database config mode (405 otherwise, matching the other admin
// configuration surfaces).
func Register(mux *http.ServeMux, cfg Config) {
	h := &handler{cfg: cfg}
	registerReviewAlert(mux, h)
	registerApprovalAlert(mux, h)
	registerConnAlert(mux, h)
	registerScriptRunAlert(mux, h)
	registerStorage(mux, h)
	registerWebhookAlert(mux, h)
	registerChannels(mux, h)
	if cfg.Directory != nil {
		mux.HandleFunc("POST /api/v1/admin/settings/alert-recipients/resolve", h.resolveRecipients)
	}
	if cfg.Settings == nil {
		return
	}
	mux.HandleFunc("GET /api/v1/admin/settings/smtp", h.getSMTP)
	if cfg.Prefs != nil {
		mux.HandleFunc("GET /api/v1/admin/settings/smtp/recipient-status", h.getRecipientStatus)
	}
	if cfg.Mutable {
		mux.HandleFunc("PUT /api/v1/admin/settings/smtp", h.setSMTP)
		if cfg.SendTest != nil {
			mux.HandleFunc("POST /api/v1/admin/settings/smtp/test", h.sendTest)
		}
	} else {
		mux.Handle("PUT /api/v1/admin/settings/smtp", cfg.ReadOnly)
		mux.Handle("POST /api/v1/admin/settings/smtp/test", cfg.ReadOnly)
	}
}

// getSMTP handles GET /api/v1/admin/settings/smtp.
//
// @Summary      Get SMTP settings
// @Description  Returns the stored SMTP configuration. The password is never returned; password_set reports whether one is stored.
// @Tags         Settings
// @Produce      json
// @Success      200  {object}  smtp.SettingsView
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/smtp [get]
func (h *handler) getSMTP(w http.ResponseWriter, r *http.Request) {
	settings, err := h.cfg.Settings.Get(r.Context())
	if errors.Is(err, smtp.ErrNotFound) {
		writeJSON(w, http.StatusOK, smtp.UnconfiguredView())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "reading smtp settings failed")
		return
	}
	writeJSON(w, http.StatusOK, settings.View())
}

// setSMTP handles PUT /api/v1/admin/settings/smtp.
//
// @Summary      Update SMTP settings
// @Description  Upserts the SMTP configuration. The password is encrypted at rest; sending an empty password keeps the stored one while the server stays the same; naming another server without its password is refused with 400 (#3504). The server and the sign-in name take up to 253 and 254 characters, the sender address 254 and the sender name 80.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        request  body  smtp.SettingsInput  true  "SMTP settings"
// @Success      200  {object}  smtp.SettingsView
// @Failure      400  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/smtp [put]
func (h *handler) setSMTP(w http.ResponseWriter, r *http.Request) {
	var req smtp.SettingsInput
	if err := h.cfg.Decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if errMsg := req.Validate(); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	err := h.cfg.Settings.Set(r.Context(), req.Settings(), h.cfg.Author(r))
	if errors.Is(err, smtp.ErrPasswordNeeded) {
		writeError(w, http.StatusBadRequest, "The server was changed. Enter the password again. The saved password is only used with its original server.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storing smtp settings failed")
		return
	}
	h.getSMTP(w, r)
}

// sendTest handles POST /api/v1/admin/settings/smtp/test.
//
// @Summary      Send a test email
// @Description  Delivers a test email through the stored SMTP settings so the configuration can be verified end to end. A failure answers 503 with failure, the kind of it (unreachable, sign_in, sender, recipient, encryption, too_long, other), and a sentence in detail; what the mail server said is in the server's log only (#3504).
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        request  body  smtp.TestEmailRequest  true  "Recipient"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Failure      503  {object}  MailFailure
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/smtp/test [post]
func (h *handler) sendTest(w http.ResponseWriter, r *http.Request) {
	var req smtp.TestEmailRequest
	if err := h.cfg.Decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if errMsg := req.Validate(); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	if err := h.cfg.SendTest(r.Context(), req.To); err != nil {
		if errors.Is(err, smtp.ErrNotConfigured) {
			writeError(w, http.StatusConflict, "SMTP is disabled; enable and save the settings first")
			return
		}
		// The kind of failure, never what the server said (#1072, #3504):
		// that stays in the log.
		writeMailFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent", "to": req.To})
}

// MailFailure is a test email the mail server did not take.
type MailFailure struct {
	problemDetail
	// Failure is the kind of it.
	Failure mailfail.Kind `json:"failure" example:"sign_in" enums:"unreachable,sign_in,sender,recipient,encryption,too_long,other"`
}

func writeMailFailure(w http.ResponseWriter, err error) {
	kind := mailfail.Other
	if failed, ok := errors.AsType[*mailfail.Error](err); ok {
		kind = failed.Kind
	}
	w.Header().Set("Content-Type", "application/problem+json")
	writeJSON(w, http.StatusServiceUnavailable, MailFailure{
		Type: "about:blank", Title: http.StatusText(http.StatusServiceUnavailable),
		Status: http.StatusServiceUnavailable, Detail: kind.Sentence(), Failure: kind,
	})
}

// getRecipientStatus handles GET /api/v1/admin/settings/smtp/recipient-status.
// It backs the test-send UI's informational opt-out notice (#1022): the test
// deliberately bypasses preference gating, so without this signal an address
// can receive test mail yet never receive notifications with nothing
// explaining why.
//
// @Summary      Notification opt-out state of an address
// @Description  Reports whether the given address has opted out of notification emails. Informational only; a test send is never blocked by it.
// @Tags         Settings
// @Produce      json
// @Param        to  query  string  true  "Recipient email address"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/smtp/recipient-status [get]
func (h *handler) getRecipientStatus(w http.ResponseWriter, r *http.Request) {
	addr, err := mail.ParseAddress(r.URL.Query().Get("to"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "to must be a valid email address")
		return
	}
	// Canonicalize as the prefs writers do, so mixed-case input finds the row.
	email := strings.ToLower(strings.TrimSpace(addr.Address))
	prefs, err := h.cfg.Prefs.Get(r.Context(), email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "reading notification preferences failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"to":        email,
		"opted_out": prefs.AllOff(),
	})
}

// problemDetail mirrors the parent admin package's RFC 9457 Problem Details
// response byte for byte, so this seam's errors are indistinguishable from
// every other admin route's.
type problemDetail struct {
	Type   string `json:"type" example:"about:blank"`
	Title  string `json:"title" example:"Not Found"`
	Status int    `json:"status" example:"404"`
	Detail string `json:"detail,omitempty" example:"resource not found"`
}

// writeJSON writes a JSON response, keeping a content type the caller
// already set (writeError's problem+json).
func writeJSON(w http.ResponseWriter, status int, v any) {
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	_ = wirejson.Encode(w, v)
}

// writeError writes a JSON error response using RFC 9457 Problem Details.
func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/problem+json")
	writeJSON(w, status, problemDetail{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
		Detail: msg,
	})
}
