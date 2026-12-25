//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Issue #3531: somebody who opens a link shared with one address is told what
// they can do, and not the address or the item. The link by email opens it
// once, in one browser. Someone signed in with another account can ask for it.
//
// Wire forms: request-link and ask take a form of strings; the share takes
// JSON strings. No parameter touched admits a second form.

// guestShare3531 shares an asset with one address and returns the asset's id
// and the link's path.
func guestShare3531(t *testing.T, c *client, name, to string) (id, link string) {
	t.Helper()
	id = saveAsset2502(t, c, name, "text/markdown", "# Only for you", nil)
	status, out := c.rest(http.MethodPost, "/api/v1/portal/assets/"+id+"/shares", jsonBody(t, map[string]any{"shared_with_email": to, "permission": "viewer"}))
	link = asString(out["share_url"])
	i := strings.Index(link, "/portal/")
	if status != http.StatusCreated || i < 0 {
		t.Fatalf("sharing with %s: %d %v", to, status, out)
	}
	return id, link[i:]
}

func TestIssue3531_AGuestIsSentALinkThatOpensItOnce(t *testing.T) {
	c := connect(t)
	stamp := time.Now().UnixNano()
	name, to := fmt.Sprintf("Acceptance 3531 %d", stamp), fmt.Sprintf("acc-3531-%d@client.example", stamp)
	_, link := guestShare3531(t, c, name, to)

	status, header, page := page3289(t, baseURL()+link, "")
	oneCard(t, "the refusal", page)
	if status != http.StatusForbidden || !strings.Contains(page, "shared something with you") || !strings.Contains(page, "Email me a link") {
		t.Fatalf("a private link opened by a stranger: %d\n%.900s", status, page)
	}
	if strings.Contains(page, to) || strings.Contains(page, name) || strings.Contains(page, "@example.com") {
		t.Error("the refusal names the address, the item or who shared it by address")
	}
	if !strings.HasPrefix(header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("the refusal's policy is %q", header.Get("Content-Security-Policy"))
	}
	if got := endpointRequest(t, baseURL(), http.MethodGet, link, nil, ""); got.status != http.StatusForbidden || strings.Contains(got.body, "<html") {
		t.Errorf("a program gets %d %.200s, want plain text as before", got.status, got.body)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	asked := endpointRequestWith(t, browser, baseURL(), http.MethodPost, link+"/request-link", http.Header{"Accept": {"text/html"}, "Content-Type": {"application/x-www-form-urlencoded"}}, "")
	if asked.status >= http.StatusInternalServerError || !strings.Contains(asked.body, "Look in your email") {
		t.Fatalf("asking for the link: %d\n%.900s", asked.status, asked.body)
	}
	// The email that says it was shared came first, and holds the share's own
	// address.
	mail := mailTo2743(t, "Your link to", to)
	m := regexp.MustCompile(`https?://[^\s"<>]+/guest\?[^\s"<>]+`).FindString(mail.text)
	if m == "" {
		t.Fatalf("the email holds no link:\n%.900s", mail.text)
	}
	u, err := url.Parse(m)
	if err != nil {
		t.Fatal(err)
	}
	opened := endpointRequestWith(t, browser, baseURL(), http.MethodGet, u.RequestURI(), http.Header{"Accept": {"text/html"}}, "")
	if opened.status != http.StatusOK || !strings.Contains(opened.body, name) {
		t.Errorf("the link from the email: %d\n%.600s", opened.status, opened.body)
	}
	_, _, again := page3289(t, baseURL()+u.RequestURI(), "")
	if strings.Contains(again, name) {
		t.Error("the link opened the item a second time, in another browser")
	}
}

func TestIssue3531_AnotherAccountAsksForAccess(t *testing.T) {
	c := connect(t)
	name := fmt.Sprintf("Acceptance 3531 ask %d", time.Now().UnixNano())
	id, link := guestShare3531(t, c, name, "somebody-else@client.example")
	browser := browserSignIn(t, baseURL(), issue1759AnalystEmail, issue1759AnalystPass)
	html := http.Header{"Accept": {"text/html"}, "Content-Type": {"application/x-www-form-urlencoded"}, "Sec-Fetch-Site": {"same-origin"}}

	refused := endpointRequestWith(t, browser, baseURL(), http.MethodGet, link, html, "")
	if refused.status != http.StatusForbidden || !strings.Contains(refused.body, "This was shared with someone else") || !strings.Contains(refused.body, issue1759AnalystEmail) {
		t.Fatalf("another account: %d\n%.900s", refused.status, refused.body)
	}
	if strings.Contains(refused.body, "somebody-else@client.example") || strings.Contains(refused.body, name) {
		t.Error("the refusal names the address it was shared with, or the item")
	}
	// A browser sends the hidden fields of the page's form with the message.
	form := url.Values{"message": {"I need it for Monday."}}
	for _, m := range regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`).FindAllStringSubmatch(refused.body, -1) {
		form.Set(m[1], m[2])
	}
	sent := endpointRequestWith(t, browser, baseURL(), http.MethodPost, link+"/ask", html, form.Encode())
	if !strings.Contains(sent.body, "Your request was sent") {
		_, card, _ := strings.Cut(sent.body, "<main")
		t.Fatalf("asking: %d\n%.1500s", sent.status, card)
	}
	_, list := c.rest(http.MethodGet, "/api/v1/portal/access-requests?target_type=asset&target_id="+id, http.NoBody)
	if !strings.Contains(asJSON(list), name) {
		t.Errorf("the owner's list lacks the request: %.600s", asJSON(list))
	}
}
