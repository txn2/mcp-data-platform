package notifyrender

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// update rewrites the golden files from the current output.
var update = flag.Bool("update", false, "rewrite golden files")

// reportBody is the document every kind's golden test renders: a heading, a
// table, a list, a code block and a link, the shapes a weekly report holds.
const reportBody = "## Revenue by region\n\n" +
	"| Region | Revenue | Change |\n| --- | ---: | ---: |\n| West | 1,204,000 | +4% |\n| East | 988,500 | ~~-1%~~ +1% |\n\n" +
	"- West led for the third week\n- East recovered\n\n" +
	"```sql\nSELECT region, SUM(amount) FROM sales GROUP BY 1\n```\n\n" +
	"See the [full report](https://portal.example.com/portal/assets/a1)."

// golden compares got with testdata/name, or rewrites it under -update.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path) // #nosec G304 -- a fixed name under testdata
	if err != nil {
		t.Fatalf("reading golden %s (run with -update to create it): %v", name, err)
	}
	if got != string(want) {
		t.Errorf("%s differs from its golden file:\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func TestMarkdownHTML_RendersTheReportShapes(t *testing.T) {
	golden(t, "report.email.html", string(markdownHTML(reportBody)))
}

func TestMarkdownHTML_EmitsNoMarkupFromTheSource(t *testing.T) {
	// A sender's markdown must not put markup of its own into the message:
	// the renderer writes raw HTML as an omission, and drops a script URL.
	for _, src := range []string{
		"<script>alert(1)</script>",
		"before <script>alert(1)</script> after",
		"<img src=x onerror=alert(1)>",
		"[click](javascript:alert(1))",
	} {
		out := string(markdownHTML(src))
		low := strings.ToLower(out)
		if strings.Contains(low, "<script") || strings.Contains(low, "onerror") || strings.Contains(low, "javascript:") {
			t.Errorf("markdownHTML(%q) = %q; it carries markup from the source", src, out)
		}
	}
}

func TestMarkdownHTML_EmptyIsEmpty(t *testing.T) {
	if got := markdownHTML("  \n"); got != "" {
		t.Errorf("markdownHTML(blank) = %q, want empty", got)
	}
}

func TestChannelEmail_TheBodyRendersAsHTMLAndTheTextKeepsTheSource(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data"})
	if err != nil {
		t.Fatal(err)
	}
	email, err := r.Render([]notification.Notification{channelNotification("Weekly", reportBody, "")})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(email.HTML, "<table>") || !strings.Contains(email.HTML, "<h2>Revenue by region</h2>") {
		t.Errorf("the HTML part did not carry the rendered table and heading:\n%s", email.HTML)
	}
	if strings.Contains(email.HTML, "| Region |") {
		t.Error("the HTML part carried the markdown source")
	}
	if !strings.Contains(email.Text, "| Region | Revenue | Change |") {
		t.Error("the text part did not carry the markdown source")
	}
}

func TestChannelEmail_StatesTheSuppressedCount(t *testing.T) {
	n := channelNotification("Feed stale", "Last row 41 minutes ago.", "")
	since := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
	n.Payload.Document.Suppressed, n.Payload.Document.SuppressedSince = 3, &since
	want := "3 repeats of this alert since 2026-10-10 09:00 UTC were not posted."
	if l := compose(n, facts{}); len(l.After) != 1 || l.After[0] != want {
		t.Errorf("After = %q, want %q", l.After, want)
	}
}

func TestChannelEmail_ADigestShowsEachDocumentsFirstParagraph(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data"})
	if err != nil {
		t.Fatal(err)
	}
	a := channelNotification("Feed stale", "First paragraph A.\n\nSecond paragraph A.", "https://p.example.com/a")
	b := channelNotification("Report ready", "First paragraph B.\n\nSecond paragraph B.", "https://p.example.com/b")
	a.Digest, b.Digest = true, true
	email, err := r.Render([]notification.Notification{a, b})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	for _, want := range []string{"First paragraph A.", "First paragraph B.", "https://p.example.com/a", "https://p.example.com/b"} {
		if !strings.Contains(email.HTML, want) {
			t.Errorf("the digest did not carry %q", want)
		}
	}
	if strings.Contains(email.HTML, "Second paragraph") || strings.Contains(email.Text, "Second paragraph") {
		t.Error("the digest carried more than each document's first paragraph")
	}
}

func TestRenderDocument_CarriesFilesAndNamesTheRestByLink(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data"})
	if err != nil {
		t.Fatal(err)
	}
	r.SetUnsubscribeURLFn(func(email, _ string) string { return "https://p.example.com/unsub?e=" + email })
	files := []notification.File{{Name: "chart.png", ContentType: "image/png", Data: []byte("png")}}
	links := []AttachmentLink{{Name: "raw.csv", URL: "https://p.example.com/portal/resources/r1"}, {Name: "gone.pdf"}}
	email, err := r.RenderDocument(channelNotification("Weekly", "body", ""), files, links)
	if err != nil {
		t.Fatalf("RenderDocument: %v", err)
	}
	if len(email.Attachments) != 1 || email.Attachments[0].Name != "chart.png" {
		t.Errorf("Attachments = %+v, want the one file", email.Attachments)
	}
	for _, want := range []string{"3 files:\n- chart.png, 3 bytes\n- raw.csv, open it in the portal: https://p.example.com/portal/resources/r1\n- gone.pdf, it could not be sent"} {
		if !strings.Contains(email.Text, want) {
			t.Errorf("the text part did not name %q:\n%s", want, email.Text)
		}
	}
	if !strings.Contains(email.HTML, `href="https://p.example.com/portal/resources/r1"`) {
		t.Error("the HTML part did not link the attachment sent by link")
	}
	if email.UnsubURL == "" {
		t.Error("the footer opt-out was dropped from a channel document's email")
	}
}

func TestFirstParagraph(t *testing.T) {
	cases := map[string]string{
		"":                      "",
		"one":                   "one",
		"  one\n\ntwo\n\nthree": "one",
		"one\nline two\n\nnext": "one\nline two",
	}
	for in, want := range cases {
		if got := firstParagraph(in); got != want {
			t.Errorf("firstParagraph(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCommentMessagesRenderAsMarkdown(t *testing.T) {
	comment := func(kind, message string) letter {
		return compose(notification.Notification{Payload: notification.Payload{Kind: kind, Message: message}}, facts{})
	}
	l := comment(notification.KindComment, "**Fixed** in `v2`, thanks @ada.l(example.com)\n\n- one\n- two")
	for _, want := range []string{"<strong>Fixed</strong>", "<code>v2</code>", "<li>one</li>", "@ada.l@example.com"} {
		if !strings.Contains(string(l.QuoteHTML), want) {
			t.Errorf("QuoteHTML %q does not contain %q", l.QuoteHTML, want)
		}
	}
	if l.Quote == "" {
		t.Error("the text part lost the message")
	}
	raw := comment(notification.KindMention, "<script>alert(1)</script> [x](javascript:alert(1))")
	if strings.Contains(string(raw.QuoteHTML), "<script>") || strings.Contains(string(raw.QuoteHTML), "javascript:") {
		t.Errorf("raw HTML or a script link reached the email: %s", raw.QuoteHTML)
	}
	if share := comment(notification.KindAsset, "**hi**"); share.QuoteHTML != "" {
		t.Error("a share's note was rendered as a comment")
	}
}

// An email loads nothing from another host, which would tell that host who
// opened it: a picture in a document is a link.
func TestMarkdownHTML_APictureIsALink(t *testing.T) {
	out := string(markdownHTML("![Sales](https://elsewhere.example.net/p.png) and [![Logo](https://a.example/l.png)](https://a.example)"))
	if strings.Contains(out, "<img") {
		t.Errorf("a picture is loaded from another host: %s", out)
	}
	for _, want := range []string{`<a href="https://elsewhere.example.net/p.png">Picture: Sales</a>`, `<a href="https://a.example">Picture: Logo</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("%s has no %s", out, want)
		}
	}
}

// A document past what mail programs show whole ends at a paragraph, and says
// where the rest is. Without a link it is sent whole.
func TestLongDocumentGoesOnInThePortal(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data"})
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("A paragraph of a report.\n\n", 4000) + "The end."
	for link, whole := range map[string]bool{"https://p.example.com/portal/assets/a1": false, "": true} {
		email, err := r.Render([]notification.Notification{channelNotification("Weekly", long, link)})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(email.HTML, "The end.") != whole || strings.Contains(email.HTML, "The report goes on.") == whole {
			t.Errorf("link %q: the end is there = %v, want %v", link, strings.Contains(email.HTML, "The end."), whole)
		}
	}
}
