package notifyrender

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// An email about General calls it by its name, and one about a project's chat names the project.
func TestChatLetter_SaysWhere(t *testing.T) {
	for _, tc := range []struct {
		id, title string
		named     bool
		want      string
	}{
		{libscope.GeneralID, "General", false, "Sam Ortiz wrote in General"},
		{libscope.GeneralID, "General", true, "Sam Ortiz mentioned you in General"},
		{"prj_1", "Website", false, "Sam Ortiz wrote in the chat of “Website”"},
		{"prj_1", "Website", true, "Sam Ortiz mentioned you in the chat of “Website”"},
	} {
		msg, err := letterRenderer(t).Render([]notification.Notification{{
			Recipient: lena, Category: "chat",
			Payload: notification.Payload{Kind: notification.KindChat, ItemID: tc.id, ItemTitle: tc.title, Actor: sam, Chat: &notification.ChatNews{Messages: 1, Named: tc.named}},
		}})
		assert.NoError(t, err)
		assert.Equal(t, tc.want, msg.Subject)
	}
}

// The Inbox keeps the row of a chat once it is read, so it does not say that it is not.
func TestTheRowOfAChatSaysNothingOfReading(t *testing.T) {
	row := func(news *notification.ChatNews) string {
		return Excerpt(notification.Notification{Payload: notification.Payload{Kind: notification.KindChat, Actor: "kim@example.com", ItemTitle: "Website", Chat: news}})
	}
	assert.Empty(t, row(nil))
	assert.Empty(t, row(&notification.ChatNews{Messages: 1, Named: true}))
	assert.Equal(t, "3 messages", row(&notification.ChatNews{Messages: 3}))
}
