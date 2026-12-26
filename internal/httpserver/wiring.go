package httpserver

import (
	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/httpserver/storagewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/tablewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/webhookwire"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// buildWebhooks assembles inbound webhooks (#1870). The source tables are
// created through the same Trino executor table registrations use.
func buildWebhooks(p *platform.Platform, address string) (*webhookwire.Webhooks, error) {
	if p == nil {
		return nil, nil //nolint:nilnil // a nil *Webhooks is a deployment without webhooks
	}
	exec := tablewire.TrinoExecutor(p)
	if exec == nil {
		return nil, nil //nolint:nilnil // as above
	}
	return webhookwire.Build(p, address, exec)
}

// enableWebhookAlerts builds the webhook receiver's alerts (#2149), posting
// through the notification substrate and linking to the portal. Nothing
// without webhooks.
func enableWebhookAlerts(hooks *webhookwire.Webhooks, p *platform.Platform, notify *notifydelivery.Handle) {
	if hooks == nil || p == nil {
		return
	}
	hooks.EnableAlerts(storagewire.AlertSender(notify), p.Config().Portal.PublicBaseURL, outsidebrand.Zone(p))
	hooks.EnableReminders(notify.Enqueuer(), p.Config().Portal.PublicBaseURL) // a mailbox's password that is waited for (#3495)
}
