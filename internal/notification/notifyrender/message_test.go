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
	if email.Subject != "Dana Reyes sent you Weekly store report" {
		t.Errorf("Subject = %q", email.Subject)
	}
	for _, want := range []string{"From Dana Reyes (dana@example.com), from the automation weekly-report.", "Two stores are below target."} {
		if !strings.Contains(email.Text, want) {
			t.Errorf("the text part does not say %q:\n%s", want, email.Text)
		}
	}
	if !strings.Contains(email.HTML, "Open report") {
		t.Error("the button does not say it opens a report")
	}
	if got := Excerpt(n); !strings.HasPrefix(got, "Bookings are up 6%") {
		t.Errorf("Excerpt = %q, want the message, not its sender line", got)
	}
}

func TestMessageEmail_WithNoNameInTheDirectory(t *testing.T) {
	n := message(nil)
	n.Payload.ItemID, n.Payload.Document.Body = "", ""
	item := buildItem(n)
	if item.Detail != "dana@example.com sent you Weekly store report" || item.Body != "From dana@example.com." || item.LinkText != channelLinkText {
		t.Errorf("item = %+v", item)
	}
	named := notification.Payload{Actor: "d@example.com", People: &notification.PeopleMessage{SenderName: "*Dana* [x](y)"}}
	if got := messageBody(named, ""); !strings.Contains(got, `\*Dana\* \[x\](y) (d@example.com)`) {
		t.Errorf("a name is read as markdown: %q", got)
	}
}

func TestMessageDigest_KeepsTheSenderAndTheFirstParagraph(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data"})
	if err != nil {
		t.Fatal(err)
	}
	data := r.buildData([]notification.Notification{
		message(&notification.PeopleMessage{SenderName: "Dana Reyes"}),
		channelNotification("Other", "One.\n\nTwo.", ""),
	})
	body := data.Items[0].Body
	if !strings.Contains(body, "From Dana Reyes") || !strings.Contains(body, "Bookings are up") || strings.Contains(body, "Two stores") {
		t.Errorf("digest body = %q", body)
	}
	if data.Items[1].Body != "One." {
		t.Errorf("a channel document's digest body = %q", data.Items[1].Body)
	}
}
