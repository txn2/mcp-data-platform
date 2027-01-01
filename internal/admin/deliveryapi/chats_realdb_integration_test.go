//go:build integration

package deliveryapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestWhoWritesToWhomIsNotShown_RealDB: an administrator sees that a message about a
// chat between people went out and to whom, and finds neither who wrote nor which
// chat it is. One about a project's chat says both.
func TestWhoWritesToWhomIsNotShown_RealDB(t *testing.T) {
	f := start(t)
	f.exec(`INSERT INTO users (email, first_name, last_name) VALUES ('sam@example.com', 'Sam', 'Okoro')`)
	f.exec(`INSERT INTO projects (id, name, created_by) VALUES ('prj_1', 'Website', 'sam@example.com')`)
	f.exec(`INSERT INTO chats (id, people_key) VALUES ('cht_secret', 'a')`)
	f.exec(`INSERT INTO chats (id, project_id) VALUES ('prj_1', 'prj_1')`)
	f.exec(`INSERT INTO chat_messages (id, chat_id, seq, change, author, body, client_key) VALUES ('msg_1', 'cht_secret', 1, 1, 'sam@example.com', 'x', 'k'),
		('msg_2', 'prj_1', 1, 1, 'sam@example.com', 'x', 'k')`)
	told := func(chat, message, title string) notification.Notification {
		return notification.Notification{Recipient: "priya@example.com", Category: notification.CategoryChat, Payload: notification.Payload{
			Kind: notification.KindChat, ItemID: chat, EventID: message, ItemTitle: title, Actor: "sam@example.com", Chat: &notification.ChatNews{Messages: 1, Seq: 1, People: 2},
		}}
	}
	direct := f.add(1, told("cht_secret", "msg_1", ""), "550 no")
	f.add(1, told("prj_1", "msg_2", "Website"), "550 no")

	var all struct{ Items []Item }
	require.Equal(t, http.StatusOK, f.ask(http.MethodGet, "list", "", &all))
	require.Len(t, all.Items, 2)
	said := map[string]Item{}
	for _, it := range all.Items {
		said[it.ID] = it
	}
	assert.Equal(t, []any{"Someone wrote to you", "", "priya@example.com", true}, []any{said[direct].Subject, said[direct].From, said[direct].To, said[direct].CanResend})

	for _, q := range []string{"sam", "okoro", "cht_secret"} {
		var found struct{ Items []Item }
		require.Equal(t, http.StatusOK, f.ask(http.MethodGet, "list?q="+q, "", &found))
		for _, it := range found.Items {
			assert.NotEqual(t, direct, it.ID, q)
		}
	}
	var one json.RawMessage
	require.Equal(t, http.StatusOK, f.ask(http.MethodGet, direct+"/page", "", &one))
	assert.NotRegexp(t, `(?i)sam@|okoro|cht_secret|msg_1`, string(one))

	f.exec(`UPDATE chat_messages SET deleted_at = NOW(), deleted_by = author WHERE id = 'msg_1'`)
	require.Equal(t, http.StatusOK, f.ask(http.MethodGet, direct+"/page", "", &one))
	assert.True(t, strings.Contains(string(one), refusals["message"]), "what was deleted is not told of again")
}
