package notifylayer

import (
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestSend_ReplyTo proves the notify tool's reply_to on an email channel
// reaches the queued document, that a value that is not one plain address is
// left off while the message is still queued and the answer says why, and that
// another kind ignores it with the same candor (#2903).
func TestSend_ReplyTo(t *testing.T) {
	withDefault := emailChannel("forms")
	withDefault.ReplyTo = "web@example.com"
	cases := []struct {
		name       string
		ch         notification.Channel
		given      string
		want, from string
		detail     string
	}{
		{"the caller's", emailChannel("forms"), "dana@example.org", "dana@example.org", notification.ReplyToFromSender, ""},
		{"none given takes the channel's", withDefault, "", "web@example.com", notification.ReplyToFromChannel, ""},
		{
			"a header injection falls back to the channel's", withDefault, "a@example.com\r\nBcc: victim@example.com", "web@example.com", notification.ReplyToFromChannel,
			"reply_to held a line break, so it was not used; sent with the channel's Reply-To, web@example.com",
		},
		{
			"a list with no default", emailChannel("forms"), "a@example.com, b@example.com", "", "",
			"reply_to held more than one address, so it was not used; replies go to the platform's sender address",
		},
		{
			"a chat channel", chatChannel("forms", "slack-ok"), "dana@example.org", "", "",
			`reply_to was not used: "forms" is a mattermost channel, and only an email channel has a Reply-To`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, queue := testHandle(t, []notification.Channel{tc.ch}, []string{"slack-ok"})
			res, _, err := h.handle(asAnalyst(t), notifyInput{Action: "send", Channel: "forms", Title: "New contact form", ReplyTo: tc.given})
			if err != nil || res.IsError {
				t.Fatalf("send: %v %s", err, resultText(t, res))
			}
			out := resultJSON(t, res)
			if got, _ := out["reply_to"].(string); got != tc.want {
				t.Errorf("answer reply_to = %q, want %q", got, tc.want)
			}
			if got, _ := out["reply_to_from"].(string); got != tc.from {
				t.Errorf("answer reply_to_from = %q, want %q", got, tc.from)
			}
			detail, _ := out["detail"].(string)
			if tc.detail != "" && !strings.Contains(detail, tc.detail) {
				t.Errorf("detail %q does not say %q", detail, tc.detail)
			}
			if tc.detail == "" && strings.Contains(detail, "reply_to") {
				t.Errorf("detail %q mentions reply_to though it was used", detail)
			}
			if strings.Contains(detail, "victim") {
				t.Error("the answer repeated the refused value")
			}
			if len(queue.rows) == 0 {
				t.Fatal("nothing was queued; a reply_to that is not used must not stop the message")
			}
			if doc := queue.rows[0].Payload.Document; doc.ReplyTo != tc.want {
				t.Errorf("queued Reply-To = %q, want %q", doc.ReplyTo, tc.want)
			}
		})
	}
}
