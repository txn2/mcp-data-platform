package operationswire

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/auditapi"
	"github.com/txn2/mcp-data-platform/internal/admin/deliveryapi"
	"github.com/txn2/mcp-data-platform/internal/admin/eventsapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
)

// events mounts what happened on the platform (#3439). Without a store of the
// log there is nothing to list.
func (of parts) events(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	layer := of.p.Audit()
	if of.db == nil || !layer.Recording() {
		return
	}
	store := layer.Store()
	eventsapi.Register(mux, auth, &eventsapi.Config{
		DB: of.db, Events: store, Titles: of.titles, KeptDays: of.p.Config().Audit.RetentionDays,
		Save: auditapi.Save(auditapi.Config{Events: store, Audit: layer.Logger(), Author: of.admin}),
	})
}

// deliveries mounts what the platform sent (#3440).
func (of parts) deliveries(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	if of.db == nil || of.notify == nil {
		return
	}
	deliveryapi.Register(mux, auth, of.sent())
}

func (of parts) sent() *deliveryapi.Config {
	return &deliveryapi.Config{
		DB: of.db, Mail: of.notify.Settings(), Admin: of.admin,
		Trail:    adminchange.Trail{Audit: of.p.Audit().Logger()},
		People:   notifydelivery.InboxRetention(of.p.Config().Notifications.InboxRetentionDays),
		Channels: notifydelivery.HistoryRetention,
	}
}
