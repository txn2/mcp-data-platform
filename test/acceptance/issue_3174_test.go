//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #3174: an answer whose request was filed for a person carries
// the request's portal address, why the person was not asked, and wording for
// a request that is filed. The address opens the page and nothing else: it
// holds no token, decision or question; opened signed out it leads to sign-in
// and then to the request; the agent's own session cannot decide it. The
// client's error, when asking failed, is bounded and printable.
//
// Wire forms: manage_site promote takes command, site, from and to as JSON
// strings; manage_approval decide takes command, id and decision as JSON
// strings; the sign-in is an HTTP GET whose return_to is URL-escaped, then the
// identity provider's form. None admits another form.

// filed3174 is the approval of a filed answer, which must be one.
func filed3174(t *testing.T, res *mcp.CallToolResult, text string) (id, link, notAsked string) {
	t.Helper()
	if !res.IsError || codeOf(res) != "APPROVAL_FILED" && !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Fatalf("the promote was not filed: %s", text)
	}
	got := asMap(asMap(res.StructuredContent)["approval"])
	id, link, notAsked = asString(got["request_id"]), asString(got["url"]), asString(got["not_asked"])
	if id == "" || id != requestIn2643(t, text) {
		t.Fatalf("the answer's approval %v is not the request it names: %s", got, text)
	}
	return id, link, notAsked
}

func promote3174(s *site2604) map[string]any {
	return map[string]any{"command": "promote", "site": s.name, "from": "dev", "to": "prod"}
}

// TestIssue3174_AFiledRequestIsLinked: the answer names the address, why it was
// not asked, and reads as a filed request; the address holds only the request's
// id, and the agent cannot decide what it filed.
func TestIssue3174_AFiledRequestIsLinked(t *testing.T) {
	s := readyToPromote2643(t)
	agent := connectAs(t, keyAdmin2604)
	res, text, err := agent.callRaw("manage_site", promote3174(s))
	if err != nil {
		t.Fatal(err)
	}
	id, link, notAsked := filed3174(t, res, text)
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || u.Path != "/portal/approvals/"+id || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		t.Errorf("the address is %q; want the portal's page of %s and nothing more", link, id)
	}
	if notAsked != "this client does not support questions" || !strings.Contains(text, notAsked) || !strings.Contains(text, link) {
		t.Errorf("not_asked is %q and the text: %s", notAsked, text)
	}
	if strings.Contains(text, "Accept to") {
		t.Errorf("a filed request tells the person to accept a question nobody was asked: %s", text)
	}

	res, text, _ = agent.callRaw("manage_approval", map[string]any{"command": "decide", "id": id, "decision": "approve"})
	if !res.IsError || s.release2617(t, "prod") != 0 {
		t.Errorf("the agent decided its own request: %s", text)
	}
	if status, got := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/portal/approvals/"+id, nil); status != http.StatusOK || got["status"] != "pending" {
		t.Errorf("after the agent tried to decide it, the request is %d %v", status, got["status"])
	}
}

// TestIssue3174_AnOlderClientIsToldWhyItWasNotAsked: an older client says what
// it supports only when it connects, and a deployment of several replicas keeps
// no connection, so its question cannot be put to it. The answer says that, and
// not that the client supports no questions, which this one does. The
// question that is put and fails is
// TestRun_AQuestionThatFailsIsFiledSayingWhy's
// (internal/persondecide), over a real session that keeps its connection.
func TestIssue3174_AnOlderClientIsToldWhyItWasNotAsked(t *testing.T) {
	s := readyToPromote2643(t)
	c := connectOlder3174(t)
	res, text, err := c.callRaw("manage_site", promote3174(s))
	if err != nil {
		t.Fatal(err)
	}
	_, link, notAsked := filed3174(t, res, text)
	if !strings.Contains(notAsked, "MCP 2025-11-25") || !strings.Contains(notAsked, "2026-07-28") || !strings.Contains(text, notAsked) {
		t.Errorf("not_asked is %q and the text: %s", notAsked, text)
	}
	if strings.Contains(text, "does not support questions") {
		t.Errorf("the answer says of a client that takes questions that it does not: %s", text)
	}
	if link == "" {
		t.Error("the answer has no address")
	}
}

// connectOlder3174 is an administrator's session whose client takes questions
// and uses the revision before the one that carries them in the call.
func connectOlder3174(t *testing.T) *client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	mc := mcp.NewClient(&mcp.Implementation{Name: "acceptance-3174", Version: "1.0.0"}, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			return &mcp.ElicitResult{Action: "accept"}, nil
		},
	})
	hc := &http.Client{Transport: authRoundTripper{key: keyAdmin2604, base: http.DefaultTransport}}
	session, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: baseURL(), HTTPClient: hc}, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		t.Fatalf("no platform answers at %s (%v); start one with `make dev`", baseURL(), err)
	}
	t.Cleanup(func() { _ = session.Close() })
	c := &client{t: t, ctx: ctx, session: session, base: baseURL(), apiKey: keyAdmin2604}
	c.sessionID = asString(c.call("platform_info", nil)["session_id"])
	c.call("search", map[string]any{
		"intent": "acceptance suite discovery", "limit": 1,
		"purpose": "The acceptance suite performs the discovery the search-first gate requires.",
	})
	return c
}

// TestIssue3174_OpenedSignedOutItReturnsToTheRequest: with no session the
// request is not served; signing in from its address lands on the same
// address, where the person reads the request.
func TestIssue3174_OpenedSignedOutItReturnsToTheRequest(t *testing.T) {
	s := readyToPromote2643(t)
	res, text, err := connectAs(t, keyAdmin2604).callRaw("manage_site", promote3174(s))
	if err != nil {
		t.Fatal(err)
	}
	id, _, _ := filed3174(t, res, text)
	path, api := "/portal/approvals/"+id, baseURL()+"/api/v1/portal/approvals/"+id

	if status, raw := rawGet(t, baseURL(), "/api/v1/portal/approvals/"+id, ""); status != http.StatusUnauthorized || strings.Contains(string(raw), s.name) {
		t.Errorf("the request read with no session: %d %.200s", status, raw)
	}
	if status, raw := rawGet(t, baseURL(), path, ""); status != http.StatusOK || strings.Contains(string(raw), s.name) {
		t.Errorf("the page opened signed out: %d; it must be the portal's page with nothing of the request", status)
	}

	hc, landed := signInFrom3174(t, path, issue2603Admin, "admin-password")
	if landed != path {
		t.Errorf("after signing in the person is at %s, want %s", landed, path)
	}
	got, err := hc.Get(api) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = got.Body.Close() }()
	raw, _ := io.ReadAll(got.Body)
	if got.StatusCode != http.StatusOK || !strings.Contains(string(raw), id) || !strings.Contains(string(raw), s.name) {
		t.Errorf("the signed-in person reads the request: %d %.300s", got.StatusCode, raw)
	}
}

// signInFrom3174 signs a person in through the identity provider from a page
// of the portal, as the sign-in button there does, and is their browser and the
// path they landed on.
func signInFrom3174(t *testing.T, path, email, password string) (hc *http.Client, landed string) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	hc = &http.Client{Jar: jar, Timeout: 30 * time.Second}
	res, err := hc.Get(baseURL() + "/portal/auth/login?return_to=" + url.QueryEscape(path)) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("opening the sign-in: %v", err)
	}
	page, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	form := regexp.MustCompile(`<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`).FindSubmatch(page)
	if form == nil {
		t.Fatalf("the identity provider's sign-in page has no form: %d %.300s", res.StatusCode, page)
	}
	res, err = hc.PostForm(html.UnescapeString(string(form[1])), url.Values{"username": {email}, "password": {password}}) // #nosec G704 -- the dev stack's identity provider
	if err != nil {
		t.Fatalf("signing in: %v", err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("signing in ended at %s with %d", res.Request.URL, res.StatusCode)
	}
	return hc, fmt.Sprint(res.Request.URL.Path)
}
