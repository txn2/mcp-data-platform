package notifyrender

import (
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// withReplyTo is a channel notification whose document carries a Reply-To.
func withReplyTo(replyTo string) notification.Notification {
	n := channelNotification("New contact form", "From dana", "")
	n.Payload.Document.ReplyTo = replyTo
	return n
}

// TestRender_DocumentReplyToReplacesTheDeployments proves an email channel
// post's Reply-To reaches the rendered email in place of portal.reply_to, and
// that a digest mixing two keeps the deployment's (#2903).
func TestRender_DocumentReplyToReplacesTheDeployments(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data", ReplyTo: "support@example.com"})
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	cases := []struct {
		name  string
		batch []notification.Notification
		want  string
	}{
		{"one post", []notification.Notification{withReplyTo("dana@example.org")}, "dana@example.org"},
		{"a bulletin agreeing", []notification.Notification{withReplyTo("web@example.com"), withReplyTo("web@example.com")}, "web@example.com"},
		{"a bulletin mixing two", []notification.Notification{withReplyTo("a@example.com"), withReplyTo("b@example.com")}, "support@example.com"},
		{"a bulletin with one missing", []notification.Notification{withReplyTo("a@example.com"), withReplyTo("")}, "support@example.com"},
		{"no Reply-To on the post", []notification.Notification{withReplyTo("")}, "support@example.com"},
		{"a value that is not one address", []notification.Notification{withReplyTo("a@example.com\r\nBcc: x@example.com")}, "support@example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			email, err := r.Render(tc.batch)
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if email.ReplyTo != tc.want {
				t.Errorf("Reply-To = %q, want %q", email.ReplyTo, tc.want)
			}
		})
	}
	email, err := r.RenderDocument(withReplyTo("dana@example.org"), nil, nil)
	if err != nil {
		t.Fatalf("RenderDocument: %v", err)
	}
	if email.ReplyTo != "dana@example.org" {
		t.Errorf("a post with attachments rendered Reply-To %q", email.ReplyTo)
	}
}
