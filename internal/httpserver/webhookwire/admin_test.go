package webhookwire

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestTheReminder (#3495): it names the mailbox, leads to where the password is
// entered, and is a message the substrate takes.
func TestTheReminder(t *testing.T) {
	r := whadmin.Reminder{To: "lee@example.com", Source: "inbox", Username: "ap`@example.com\nx", Host: "mail.example.com", By: "dana@example.com"}
	m := reminder(r, "https://portal.example.com")
	require.NoError(t, notification.ValidateDocument(m.Document))
	assert.Equal(t, "lee@example.com", m.To[0].Address)
	assert.Equal(t, "dana@example.com", m.Sender)
	assert.Equal(t, "https://portal.example.com/portal/profile", m.Document.Link)
	assert.Contains(t, m.Document.Body, "`ap'@example.com x`", "a value does not end the code it is shown in")
	assert.Equal(t, 0, strings.Count(m.Document.Body, "`")%2)
	r.By = ""
	assert.Equal(t, platformSender, reminder(r, "").Sender)

	var none *Webhooks
	none.EnableReminders(nil, "")
}
