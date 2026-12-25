package notifyrender

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestExcerpt (#2906): an Inbox row quotes the message the email quotes,
// else the start of the document it carries, cut at a word and marked.
func TestExcerpt(t *testing.T) {
	msg := notification.Notification{Payload: notification.Payload{Kind: notification.KindComment, Message: "  Can you check row 4?  "}}
	if got := Excerpt(msg); got != "Can you check row 4?" {
		t.Errorf("Excerpt(message) = %q", got)
	}
	doc := notification.Notification{Payload: notification.Payload{
		Kind:     notification.KindChannel,
		Document: &notification.Document{Title: "Weekly", Body: "Revenue rose."},
	}}
	if got := Excerpt(doc); !strings.Contains(got, "Revenue rose.") {
		t.Errorf("Excerpt(document) = %q; want the start of what it says", got)
	}
	if got := Excerpt(notification.Notification{Payload: notification.Payload{Kind: notification.KindAsset}}); got != "" {
		t.Errorf("Excerpt(nothing to quote) = %q", got)
	}

	long := strings.Repeat("word ", 80)
	got := cut(strings.TrimSpace(long), quoteLength)
	if utf8.RuneCountInString(got) > quoteLength+1 || !strings.HasSuffix(got, "word…") {
		t.Errorf("cut(long) = %q; want it cut at a word and marked", got)
	}
	unbroken := strings.Repeat("é", quoteLength+10)
	if got := cut(unbroken, quoteLength); utf8.RuneCountInString(got) != quoteLength+1 || !utf8.ValidString(got) {
		t.Errorf("cut(no spaces) = %d runes; want the cut on a rune boundary", utf8.RuneCountInString(got))
	}
}

// TestSubject_NamesThePersonaAShareWasAddressedTo (#2906): a member told of
// a persona share reads who it was shared with.
func TestSubject_NamesThePersonaAShareWasAddressedTo(t *testing.T) {
	n := notification.Notification{Payload: notification.Payload{Kind: notification.KindAsset, Actor: "alice@example.com", ItemTitle: "Q3", Persona: "Finance"}}
	if got := Subject(n); got != "alice@example.com shared “Q3” with Finance" {
		t.Errorf("Subject = %q", got)
	}
	n.Payload.Persona = ""
	if got := Subject(n); !strings.HasSuffix(got, "with you") {
		t.Errorf("Subject = %q", got)
	}
	for _, kind := range []string{notification.KindResource, notification.KindSite} {
		n := notification.Notification{Payload: notification.Payload{Kind: kind, Actor: "a@b.io", ItemTitle: "x", Persona: "Finance"}}
		if got := Subject(n); !strings.HasSuffix(got, "with Finance") {
			t.Errorf("%s Subject = %q", kind, got)
		}
	}
}
