package notifyrender

import (
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

func message(people *notification.PeopleMessage) notification.Notification {
	n := channelNotification("Weekly store report", "Bookings are up 6% on last week.\n\nTwo stores are below target.", "https://portal.example.com/a/1")
	n.Category, n.Payload.Kind, n.Payload.ItemID = notification.CategoryMessage, notification.KindMessage, "ast_1"
	n.Payload.Actor, n.Payload.People = "dana@example.com", people
	return n
}

// A message says who it is from by name and address, in the subject, the
// email and the Inbox row (#3044).
func TestMessageEmail_SaysWhoSentIt(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data"})
	if err != nil {
		t.Fatal(err)
	}
	n := message(&notification.PeopleMessage{SenderName: "Dana Reyes", Automation: "weekly-report"})
	email, err := r.Render([]notification.Notification{n})
	if err != nil {
		t.Fatal(err)
	}
	if email.Subject != "Weekly store report" || email.SenderName("") != "Dana Reyes via ACME Data" {
		t.Errorf("From = %q, Subject = %q", email.SenderName(""), email.Subject)
	}
	if got := Subject(n); got != "Dana Reyes sent you “Weekly store report”" {
		t.Errorf("the Inbox line = %q", got)
	}
	for _, want := range []string{"Sent by Dana Reyes (dana@example.com), by the automation weekly-report.", "Two stores are below target."} {
		if !strings.Contains(email.Text, want) {
			t.Errorf("the text part does not say %q:\n%s", want, email.Text)
		}
	}
	if !strings.Contains(email.HTML, "Open the report") {
		t.Error("the button does not say it opens a report")
	}
	if got := Excerpt(n); !strings.HasPrefix(got, "Bookings are up 6%") {
		t.Errorf("Excerpt = %q, want the message, not its sender line", got)
	}
}

func TestMessageEmail_WithNoNameInTheDirectory(t *testing.T) {
	n := message(nil)
	n.Payload.ItemID, n.Payload.Link, n.Payload.Document.Body = "", "", ""
	l := compose(n, facts{})
	if l.Line != "dana@example.com sent you “Weekly store report”" || l.Paras[0].String() != "Sent by dana@example.com." || l.Button != openIt {
		t.Errorf("letter = %+v", l)
	}
}

// A person writes their own name, so it can neither end the name in the
// header nor stand there as another address.
func TestSender(t *testing.T) {
	for person, want := range map[string]string{
		"":                                  "ACME Data",
		"Dana Reyes":                        "Dana Reyes via ACME Data",
		"Support\" <boss@example.com>\r\nX": "Support boss example.com X via ACME Data",
		strings.Repeat("Alexandra ", 20):    strings.TrimSpace(strings.Repeat("Alexandra ", 8)) + "… via ACME Data",
	} {
		if got := sender(person, "ACME Data"); got != want {
			t.Errorf("sender(%q) = %q, want %q", person, got, want)
		}
	}
	if got := sender("Dana", ""); got != "Dana" {
		t.Errorf("sender without a brand = %q", got)
	}
}

func TestMessageDaily_KeepsTheSenderAndTheFirstParagraph(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data"})
	if err != nil {
		t.Fatal(err)
	}
	email, err := r.Render([]notification.Notification{
		message(&notification.PeopleMessage{SenderName: "Dana Reyes"}),
		channelNotification("Other", "One.\n\nTwo.", ""),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Dana Reyes sent you “Weekly store report”", "Bookings are up", "- Other\n  One."} {
		if !strings.Contains(email.Text, want) {
			t.Errorf("the daily email does not say %q:\n%s", want, email.Text)
		}
	}
	if strings.Contains(email.Text, "Two") {
		t.Error("the daily email goes on past a first paragraph")
	}
}

// TestWho_AnAddressNobodyConfirmedIsNotWritten: the reader sees who it is, and
// never the address the platform made for them.
func TestWho_AnAddressNobodyConfirmedIsNotWritten(t *testing.T) {
	const made = "dana.example.com-1f2e@unverified.local"
	for want, people := range map[string]map[string]string{
		"Dana Reyes (address not confirmed)": {made: "Dana Reyes"},
		"Somebody (address not confirmed)":   {},
	} {
		f := facts{people: people}
		if f.who(made) != want || f.full(made) != want {
			t.Errorf("who %q, full %q; want %q", f.who(made), f.full(made), want)
		}
	}
	if got := (facts{people: map[string]string{"dana@example.com": "Dana Reyes"}}).full("dana@example.com"); got != "Dana Reyes (dana@example.com)" {
		t.Errorf("full = %q", got)
	}
}
