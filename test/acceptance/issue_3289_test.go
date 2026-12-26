//go:build integration

package acceptance

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

// Issue #3289: the pages and emails the server draws for people who may have
// no account share the portal's colors and one frame. Each criterion fetches
// the page or email a person is sent, from a running platform.
//
// Wire forms: the key's roles are a JSON array; manage_asset and notify take
// strings and a list of recipients; the unsubscribe page is a GET. No
// parameter touched admits a second form.

// page3289 fetches a page the way a browser opens it.
func page3289(t *testing.T, address, apiKey string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, http.NoBody)
	if err != nil {
		t.Fatalf("building the request for %s: %v", address, err)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	if apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("opening %s: %v", address, err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("reading %s: %v", address, err)
	}
	return res.StatusCode, res.Header, string(body)
}

// inPortalColors fails unless the page declares every portal color for both
// themes and follows the reader's system.
func inPortalColors(t *testing.T, what, page string) {
	t.Helper()
	for _, c := range pageframe.Colors() {
		for _, value := range []string{c.Light, c.Dark} {
			if !strings.Contains(page, "--"+c.Name+":"+value) {
				t.Errorf("%s does not draw --%s as %s", what, c.Name, value)
			}
		}
	}
	if !strings.Contains(page, "prefers-color-scheme: dark") {
		t.Errorf("%s does not follow a dark system", what)
	}
}

// oneCard fails unless the page is the shared frame: one card with one
// heading, readable with no script and nothing fetched, and not indexed.
func oneCard(t *testing.T, what, page string) {
	t.Helper()
	inPortalColors(t, what, page)
	if strings.Count(page, "<h1") != 1 || !strings.Contains(page, `<section class="card">`) {
		t.Errorf("%s is not one card with one heading:\n%.600s", what, page)
	}
	if strings.Contains(page, "<script") || regexp.MustCompile(`<link[^>]+stylesheet`).MatchString(page) {
		t.Errorf("%s needs a script or a style sheet of its own", what)
	}
	if !strings.Contains(page, `<meta name="robots" content="noindex">`) {
		t.Errorf("%s may be indexed", what)
	}
}

// TestIssue3289_SomeoneWithNoPersonaIsToldSoOnTheSharedCard: opening the
// portal with an account no persona admits answers 403 with a page that says
// so and offers signing out, and names no role the account holds.
func TestIssue3289_SomeoneWithNoPersonaIsToldSoOnTheSharedCard(t *testing.T) {
	admin := connect(t)
	const role = "issue-3289-role-no-persona-lists"
	out := issue1705Create(t, admin, fmt.Sprintf("acc-3289-%d", time.Now().UnixNano()), `["`+role+`"]`)
	key, _ := out["key"].(string)
	if key == "" {
		t.Fatalf("the created key was not returned")
	}
	status, header, page := page3289(t, baseURL()+"/api/v1/portal/me", key)
	if status != http.StatusForbidden || !strings.HasPrefix(header.Get("Content-Type"), "text/html") {
		t.Fatalf("status %d, type %q; want a 403 page", status, header.Get("Content-Type"))
	}
	oneCard(t, "the no-access page", page)
	for _, want := range []string{"You do not have access yet", "An administrator gives access by assigning a role", `href="/portal/auth/logout"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the no-access page does not hold %q", want)
		}
	}
	if strings.Contains(page, role) || strings.Contains(page, key) {
		t.Error("the no-access page repeats the account's role or key")
	}
	if csp := header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'none'") {
		t.Errorf("the no-access page's policy is %q", csp)
	}
}

// TestIssue3289_AnEmailAndItsUnsubscribePageLookLikeThePortal: a channel email
// carries the portal's colors on its elements, needs nothing fetched, and
// escapes what the sender wrote; its unsubscribe page is the shared card.
func TestIssue3289_AnEmailAndItsUnsubscribePageLookLikeThePortal(t *testing.T) {
	c := connect(t)
	const channel, to = "acc-3289-mail", "acc-3289@client.example"
	putChannel(t, c, channel, map[string]any{"kind": "email", "recipients": []string{to}})
	t.Cleanup(func() { deleteChannel(t, c, channel) })
	marker := fmt.Sprintf("acc-3289 %d", time.Now().UnixNano())
	c.call("notify", map[string]any{"action": "send", "channel": channel, "title": marker, "body": `Totals <script>alert(1)</script> [[button]] {card}`})

	mail := mailTo2743(t, marker, to)
	if !strings.Contains(mail.html, `content="light dark"`) || !strings.Contains(mail.html, "background-color:#") {
		t.Errorf("the email has no colors on its elements, or no dark theme:\n%.800s", mail.html)
	}
	for _, never := range []string{"<script", "<link", "url(", "var(", "@import"} {
		if strings.Contains(mail.html, never) {
			t.Errorf("the email holds %q", never)
		}
	}
	if !strings.Contains(mail.html, "[[button]] {card}") {
		t.Error("what the sender wrote was read as a part of the design")
	}

	status, _, page := page3289(t, unsubscribeLink2906(t, mail), "")
	if status != http.StatusOK {
		t.Fatalf("the unsubscribe page: %d", status)
	}
	oneCard(t, "the unsubscribe page", page)
	if !strings.Contains(page, `method="post"`) {
		t.Error("the unsubscribe page offers no button that works without a script")
	}
}

// TestIssue3289_ASharedAssetIsInThePortalsColors: the page behind a public
// link, opened signed out, is drawn in the portal's colors, and a link that
// leads nowhere says nothing about whether an item exists.
func TestIssue3289_ASharedAssetIsInThePortalsColors(t *testing.T) {
	c := connect(t)
	id := saveAsset2502(t, c, "Acceptance 3289", "text/markdown", "# Quarterly totals", nil)
	status, _, page := page3289(t, baseURL()+issue2501PublicShare(t, c, id), "")
	if status != http.StatusOK || !strings.Contains(page, "Acceptance 3289") {
		t.Fatalf("the shared page: %d\n%.400s", status, page)
	}
	inPortalColors(t, "the shared page", page)

	status, _, page = page3289(t, baseURL()+"/portal/view/acc-3289-no-such-link", "")
	if status == http.StatusOK || strings.Contains(page, id) || strings.Contains(page, "Acceptance 3289") {
		t.Errorf("a link that leads nowhere answers %d:\n%.400s", status, page)
	}
}
