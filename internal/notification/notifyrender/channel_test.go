package notifyrender

import (
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// channelNotification is one queued channel document addressed to a person on
// an email channel's list.
func channelNotification(title, body, link string) notification.Notification {
	doc := notification.Document{Title: title, Body: body, Link: link}
	return notification.Notification{
		Recipient: "reader@example.com",
		Category:  notification.CategoryChannel,
		Payload: notification.Payload{
			Kind: notification.KindChannel, ItemTitle: title, Link: link,
			Actor: "sender@example.com", Document: &doc,
		},
	}
}

func TestChannelEmail_SubjectIsTheDocumentsOwnTitle(t *testing.T) {
	// Not "so-and-so sent you ...": a channel document is written to be read
	// on its own, and its title is the sentence composed for this line.
	r, err := NewRenderer(Branding{Name: "ACME Data"})
	if err != nil {
		t.Fatal(err)
	}
	email, err := r.Render([]notification.Notification{
		channelNotification("Weekly revenue report", "Revenue rose 4%.", "https://portal.example.com/a/1"),
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if email.Subject != "Weekly revenue report" {
		t.Errorf("Subject = %q, want the document's title unchanged", email.Subject)
	}
	if !strings.Contains(email.Text, "Revenue rose 4%.") {
		t.Errorf("the body did not reach the text part: %q", email.Text)
	}
	if !strings.Contains(email.HTML, "https://portal.example.com/a/1") {
		t.Error("the link did not reach the HTML part")
	}
}

func TestChannelEmail_TheBodyIsProseNotAQuotation(t *testing.T) {
	n := channelNotification("Alert", "queue depth 812", "")
	n.Payload.Message = "should not be quoted"
	l := compose(n, facts{})
	if l.Quote != "" || l.Body != "queue depth 812" {
		t.Errorf("Quote = %q and Body = %q; a document is not something a colleague said", l.Quote, l.Body)
	}
}

func TestChannelEmail_FallsBackToTheItemTitle(t *testing.T) {
	// A row whose payload lost its document still has a subject rather than
	// an empty line.
	n := channelNotification("Fallback title", "", "")
	n.Payload.Document = nil
	if got := Subject(n); got != "Fallback title" {
		t.Errorf("Subject = %q, want the payload's item title", got)
	}
	if got := compose(n, facts{}).Body; got != "" {
		t.Errorf("Body = %q, want empty for a row with no document", got)
	}
}

// The button says where it leads, and an email without a link has none.
func TestDocumentEmail_TheButtonSaysWhereItLeads(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data", BaseURL: "https://p.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	for link, words := range map[string]string{
		"https://p.example.com/portal/admin/storage":          "Open Storage:",
		"https://p.example.com/portal/automations/s1/runs/r1": "See the run:",
		"https://p.example.com/portal/assets/a1":              "Open the report:",
		"https://elsewhere.example.net/anything":              "Open it:",
		"":                                                    "",
	} {
		email, err := r.Render([]notification.Notification{channelNotification("Weekly", "Body.", link)})
		if err != nil {
			t.Fatal(err)
		}
		if link == "" && strings.Contains(email.HTML, `class="mf-button"`) {
			t.Error("a document with no link has a button")
		}
		if !strings.Contains(email.Text, words) {
			t.Errorf("%s: the text part has no %q", link, words)
		}
	}
}

func TestAlertDocument_SaysWhatTheEmailSays(t *testing.T) {
	p := notification.Payload{
		Kind: notification.KindScriptRun, ItemTitle: "nightly-load", Link: "https://p/portal/automations/s1/runs/r1",
		Message: "Failure:\nError: division by zero",
	}
	doc := AlertDocument(p)
	n := notification.Notification{Payload: p}
	if doc.Title != Subject(n) || doc.Link != p.Link {
		t.Errorf("document %+v, want the email's subject and the payload's link", doc)
	}
	if !strings.Contains(doc.Body, "division by zero") {
		t.Errorf("body = %q, want the failure", doc.Body)
	}
	quoted := AlertDocument(notification.Payload{Kind: notification.KindAsset, ItemTitle: "x", Actor: "a@example.com", Message: "look"})
	if !strings.HasSuffix(quoted.Body, "look") {
		t.Errorf("a payload with only a message: body = %q", quoted.Body)
	}
}
