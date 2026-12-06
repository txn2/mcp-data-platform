package admin

import (
	"cmp"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/settingsapi"
)

// requestAuthor resolves the acting admin for audit columns: email, else
// user ID, else empty.
func requestAuthor(r *http.Request) string {
	if user := GetUser(r.Context()); user != nil {
		return cmp.Or(user.Email, user.UserID)
	}
	return ""
}

// registerSettingsRoutes mounts the platform settings surface (#631; SMTP
// first, then the review-queue alert threshold in #803, the
// connection-revocation alert in #1694, and the notification channels in
// #1720), implemented in the settingsapi subpackage.
func (h *Handler) registerSettingsRoutes() {
	settingsapi.Register(h.mux, settingsapi.Config{
		Settings:         h.deps.NotificationSettings,
		SendTest:         h.deps.SendTestEmail,
		Prefs:            h.deps.NotificationPrefs,
		ReviewAlert:      h.deps.ReviewQueueAlert,
		ApprovalAlert:    h.deps.ApprovalQueueAlert,
		ConnectionAlert:  h.deps.ConnectionAlert,
		ScriptRunAlert:   h.deps.ScriptRunAlert,
		Storage:          h.deps.StorageSettings,
		WebhookAlert:     h.deps.WebhookAlert,
		Channels:         h.deps.NotificationChannels,
		Recipients:       h.deps.AlertRecipients,
		Directory:        h.deps.AlertDirectory,
		SendChannelTest:  h.deps.SendChannelTest,
		ChannelActivity:  h.deps.ChannelActivity,
		ConnectionExists: h.deps.APIConnectionExists,
		Mutable:          h.isMutable(),
		Author:           requestAuthor,
		Decode:           decodeStrict,
		ReadOnly:         h.readOnlyMethod(),
	})
}
