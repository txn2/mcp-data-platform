package notification

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestReplyTo holds a message's Reply-To to one plain address (#2903): the
// value often comes from a public form and is written into a mail header, so
// each shape that could add a header, a recipient or a name is refused, and
// the reason never repeats the value.
func TestReplyTo(t *testing.T) {
	cases := []struct {
		name, in, want, reason string
	}{
		{"empty is none", "", "", ""},
		{"blank is none", "   ", "", ""},
		{"plain address", "dana.reyes@example.org", "dana.reyes@example.org", ""},
		{"trimmed", "  dana@example.org ", "dana@example.org", ""},
		{"CRLF header injection", "a@example.com\r\nBcc: victim@example.com", "", "held a line break"},
		{"bare LF", "a@example.com\nX: y", "", "held a line break"},
		{"bare CR", "a@example.com\rX: y", "", "held a line break"},
		{"comma list", "a@example.com, b@example.com", "", "held more than one address"},
		{"semicolon list", "a@example.com;b@example.com", "", "held more than one address"},
		{"display name", "Dana <dana@example.org>", "", "held a name or angle brackets; give the address alone"},
		{"angle brackets alone", "<dana@example.org>", "", "held a name or angle brackets; give the address alone"},
		{"quoted name", `"Dana" dana@example.org`, "", "held a name or angle brackets; give the address alone"},
		{"tab", "a@exa\tmple.com", "", "held a character that is not printable"},
		{"nul", "a@exa\x00mple.com", "", "held a character that is not printable"},
		{"bidi override", "a@exa\u202emple.com", "", "held a character that is not printable"},
		{"no at", "not-an-address", "", "is not an email address"},
		{"space inside", "dana reyes@example.org", "", "is not an email address"},
		{"too long", strings.Repeat("a", 250) + "@example.com", "", "is longer than 254 characters"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReplyTo(tc.in)
			if got != tc.want {
				t.Errorf("ReplyTo(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if tc.reason == "" {
				if err != nil {
					t.Fatalf("ReplyTo(%q) refused: %v", tc.in, err)
				}
				return
			}
			var re *ReplyToError
			if !errors.As(err, &re) || re.Reason != tc.reason {
				t.Fatalf("ReplyTo(%q) err = %v, want reason %q", tc.in, err, tc.reason)
			}
			if strings.TrimSpace(tc.in) != "" && strings.Contains(err.Error(), strings.TrimSpace(tc.in)) {
				t.Errorf("the refusal %q repeats the value it refused", err)
			}
			if err.Error() != "reply_to "+tc.reason {
				t.Errorf("Error() = %q", err)
			}
		})
	}
}

func TestValidateChannel_ReplyTo(t *testing.T) {
	email := Channel{Name: "forms", Kind: ChannelKindEmail, Mode: ChannelModeImmediate, Recipients: []string{"web@example.com"}}
	ok := email
	ok.ReplyTo = "support@example.com"
	if err := ValidateChannel(ok); err != nil {
		t.Errorf("an email channel's plain Reply-To was refused: %v", err)
	}
	bad := email
	bad.ReplyTo = "Web Team <web@example.com>, sales@example.com"
	err := ValidateChannel(bad)
	if err == nil || !strings.Contains(err.Error(), "enter one address with no name, such as support@example.com") {
		t.Errorf("a list with a name was not refused with the remedy: %v", err)
	}
	chat := Channel{Name: "ops", Kind: ChannelKindSlack, Mode: ChannelModeImmediate, Connection: "bot", Target: "C1", ReplyTo: "a@example.com"}
	if err := ValidateChannel(chat); err == nil || !strings.Contains(err.Error(), "reply_to is for an email channel") {
		t.Errorf("a slack channel's Reply-To was not refused: %v", err)
	}
}

func TestSettleReplyTo(t *testing.T) {
	email := Channel{Name: "forms", Kind: ChannelKindEmail, ReplyTo: "web@example.com"}
	noDefault := Channel{Name: "forms", Kind: ChannelKindEmail}
	cases := []struct {
		name               string
		ch                 Channel
		given              string
		want, from, refuse string
	}{
		{"the sender's wins", email, "dana@example.org", "dana@example.org", ReplyToFromSender, ""},
		{"none given takes the channel's", email, "", "web@example.com", ReplyToFromChannel, ""},
		{"a refused one falls back to the channel's", email, "a@example.com\r\nBcc: x@example.com", "web@example.com", ReplyToFromChannel, "held a line break"},
		{"a refused one with no default leaves none", noDefault, "a, b", "", "", "held more than one address"},
		{"no sender, no default", noDefault, "", "", "", ""},
		{"a chat channel carries none", Channel{Kind: ChannelKindSlack}, "dana@example.org", "", "", ""},
		{"a webhook carries none even refused", Channel{Kind: ChannelKindWebhook}, "a\nb", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SettleReplyTo(Document{Title: "t", ReplyTo: tc.given}, tc.ch)
			if got.ReplyTo != tc.want || got.ReplyToFrom != tc.from || got.ReplyToRefused != tc.refuse {
				t.Errorf("settled %q from %q refused %q, want %q from %q refused %q",
					got.ReplyTo, got.ReplyToFrom, got.ReplyToRefused, tc.want, tc.from, tc.refuse)
			}
		})
	}
}

// TestNotifyChannel_QueuesTheSettledReplyTo proves the rows an email channel
// fans out to carry the settled Reply-To and never the refused value, so the
// worker has nothing unchecked to write into a header (#2903).
func TestNotifyChannel_QueuesTheSettledReplyTo(t *testing.T) {
	e, queue := channelEnqueuer(t, nil)
	ch := Channel{
		Name: "forms", Kind: ChannelKindEmail, Enabled: true, Mode: ChannelModeImmediate,
		Recipients: []string{"a@example.com", "b@example.com"}, ReplyTo: "web@example.com",
	}
	doc := Document{Title: "New contact form", ReplyTo: "dana@example.org\r\nBcc: victim@example.com"}
	if _, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "script:1", Document: doc}); err != nil {
		t.Fatalf("NotifyChannel: %v", err)
	}
	if len(queue.enqueued) != 2 {
		t.Fatalf("wrote %d rows, want 2", len(queue.enqueued))
	}
	for _, n := range queue.enqueued {
		d := n.Payload.Document
		if d.ReplyTo != "web@example.com" || d.ReplyToFrom != ReplyToFromChannel || d.ReplyToRefused != "held a line break" {
			t.Errorf("row for %s carries %q from %q refused %q", n.Recipient, d.ReplyTo, d.ReplyToFrom, d.ReplyToRefused)
		}
		if strings.Contains(d.ReplyTo, "victim") {
			t.Error("the refused value reached the queued document")
		}
	}
}
