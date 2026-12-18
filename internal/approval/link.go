package approval

import (
	"net/url"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// PortalLink is the portal address that opens one request (#2725), whatever
// its status, or the Approvals page for no id; empty when the deployment has
// no public address. The page is the request's own, which the people it names
// and its requester open whatever their portal areas (#2907). It names the
// request and nothing else: the address opens the page, and deciding takes a
// signed-in person who may (#3174).
func PortalLink(baseURL, requestID string) string {
	if requestID == "" {
		return notification.PortalLink(baseURL, "/approvals")
	}
	return notification.PortalLink(baseURL, "/approvals/"+url.PathEscape(requestID))
}
