package notifyrender

import (
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// footerBranding is the configured help/about footer most tests render with.
func footerBranding() Branding {
	return Branding{
		Name:            "ACME Data Platform",
		BaseURL:         "https://data.example.com",
		ImplementorName: "ACME Corp",
		ImplementorURL:  "https://acme.example.com",
		AboutText:       "The ACME data portal delivers curated datasets and reports.",
		SupportContact:  "help@example.com",
	}
}

func footerRenderer(t *testing.T) *Renderer {
	t.Helper()
	r, err := NewRenderer(footerBranding())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestRender_FooterOnAllMailTypes proves the about/support block reaches the
// HTML and text parts of every outgoing mail type (#1023): notifications,
// one-time guest links, and the admin test send.
func TestRender_FooterOnAllMailTypes(t *testing.T) {
	r := footerRenderer(t)
	about := footerBranding().AboutText

	renderAll := map[string]func() (*Email, error){
		"notification": func() (*Email, error) {
			return r.Render([]notification.Notification{{
				Recipient: "a@b.io",
				Payload:   notification.Payload{Kind: notification.KindAsset, ItemTitle: "T", Actor: "x@y.z"},
			}})
		},
		"guest link": func() (*Email, error) {
			return r.RenderGuestLink(GuestLink{To: "a@b.io", URL: "https://x.io/portal/view/t/guest?otk=o", Item: "Report", Kind: "asset"})
		},
		"admin test": func() (*Email, error) { return r.RenderTest("a@b.io") },
	}
	for name, render := range renderAll {
		t.Run(name, func(t *testing.T) {
			email, err := render()
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			for _, want := range []string{about, "help@example.com"} {
				if !strings.Contains(email.HTML, want) {
					t.Errorf("HTML missing %q", want)
				}
				if !strings.Contains(email.Text, want) {
					t.Errorf("Text missing %q", want)
				}
			}
			if !strings.Contains(email.HTML, `href="mailto:help@example.com"`) {
				t.Error("HTML must link an email support contact as mailto:")
			}
		})
	}
}

// With nothing configured the footer is the line that says why the email came.
func TestRender_NothingConfiguredLeavesNothing(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data Platform"})
	if err != nil {
		t.Fatal(err)
	}
	email, err := r.RenderTest("a@b.io")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(email.HTML, "Need help") || strings.Contains(email.HTML, "is run by") || strings.Count(email.HTML, `class="mf-small"`) != 1 {
		t.Errorf("a footer line nobody configured is drawn:\n%s", email.HTML)
	}
	if want := "\n--\nYou are receiving this email because an administrator sent a test to this address.\nACME Data Platform\n"; !strings.HasSuffix(email.Text, want) {
		t.Errorf("the text part ends with %q", email.Text[max(0, len(email.Text)-160):])
	}
}

// TestRender_FooterURLContact covers the URL spelling of the support contact.
func TestRender_FooterURLContact(t *testing.T) {
	r, err := NewRenderer(Branding{
		Name:           "ACME Data Platform",
		SupportContact: "https://help.example.com/support",
	})
	if err != nil {
		t.Fatal(err)
	}
	email, err := r.RenderTest("a@b.io")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(email.HTML, `href="https://help.example.com/support"`) {
		t.Error("HTML must link a URL support contact directly")
	}
	if !strings.Contains(email.Text, "Need help? Write to https://help.example.com/support") {
		t.Error("text part missing the support contact line")
	}
	if strings.Contains(email.HTML, "mailto:") {
		t.Error("a URL contact must not render as mailto:")
	}
}

// TestRender_FooterAboutOnly covers the about-text-only spelling: no support
// line, no dangling "Need help" copy.
func TestRender_FooterAboutOnly(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data Platform", AboutText: "About this portal."})
	if err != nil {
		t.Fatal(err)
	}
	email, err := r.RenderTest("a@b.io")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(email.HTML, "About this portal.") {
		t.Error("HTML missing about text")
	}
	if strings.Contains(email.HTML, "Need help") || strings.Contains(email.Text, "Need help") {
		t.Error("no support line without a support contact")
	}
}

// TestRender_ReplyToStamped proves the branding Reply-To reaches every
// rendered Email so the sender can emit the header, and stays empty when
// unconfigured.
func TestRender_ReplyToStamped(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data Platform", ReplyTo: "support@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	email, err := r.RenderTest("a@b.io")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if email.ReplyTo != "support@example.com" {
		t.Errorf("ReplyTo = %q; want the branding address", email.ReplyTo)
	}

	plain, err := testRenderer(t).RenderTest("a@b.io")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if plain.ReplyTo != "" {
		t.Errorf("unconfigured branding must leave ReplyTo empty, got %q", plain.ReplyTo)
	}
}

// TestRender_ADeliveryListCarriesNoUnsubscribe (#2743): an email of a
// delivery-list channel carries neither the preferences nor the unsubscribe
// line nor the List-Unsubscribe headers, as a document with attachments and
// as a digest of such rows; a digest holding any other row keeps both.
func TestRender_ADeliveryListCarriesNoUnsubscribe(t *testing.T) {
	r := footerRenderer(t)
	r.SetUnsubscribeURLFn(func(string, string) string { return "https://data.example.com/portal/notifications/unsubscribe?tok=x" })
	row := func(list bool) notification.Notification {
		return notification.Notification{Recipient: "data@client.example", Payload: notification.Payload{
			Kind: notification.KindChannel, ItemTitle: "Weekly export", DeliveryList: list,
			Document: &notification.Document{Title: "Weekly export", Body: "Attached."},
		}}
	}
	check := func(name string, e *Email, err error, wantFooter bool) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for part, body := range map[string]string{"html": e.HTML, "text": e.Text} {
			has := strings.Contains(body, "/notifications/unsubscribe") || strings.Contains(body, "/portal/settings")
			if has != wantFooter {
				t.Errorf("%s %s part: footer present = %v, want %v", name, part, has, wantFooter)
			}
		}
		if (e.UnsubURL != "") != wantFooter {
			t.Errorf("%s: UnsubURL = %q; the List-Unsubscribe headers follow it", name, e.UnsubURL)
		}
	}
	e, err := r.RenderDocument(row(true), nil, nil)
	check("delivery-list document", e, err, false)
	e, err = r.Render([]notification.Notification{row(true), row(true)})
	check("delivery-list digest", e, err, false)
	e, err = r.Render([]notification.Notification{row(true), row(false)})
	check("mixed digest", e, err, true)
	e, err = r.RenderDocument(row(false), nil, nil)
	check("ordinary channel document", e, err, true)
}
