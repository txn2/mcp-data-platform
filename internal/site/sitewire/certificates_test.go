package sitewire

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site/sitecert"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// The managers are told through the notification queue the server hands
// the runtime; a deployment with no sites, or no queue, tells no one (#3114).
func TestTellManagersThrough(t *testing.T) {
	var none *Runtime
	none.TellManagersThrough(&notification.Enqueuer{})
	rt := &Runtime{}
	rt.TellManagersThrough(&notification.Enqueuer{})
	rt.Certificates = &sitecert.Service{}
	rt.TellManagersThrough(nil)
	assert.Nil(t, rt.Certificates.Notifier)
	q := &notification.Enqueuer{}
	rt.TellManagersThrough(q)
	assert.Same(t, q, rt.Certificates.Notifier)
}
