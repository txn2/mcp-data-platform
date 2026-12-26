//go:build integration

package acceptance

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Issue #3532: the page that asks whether an application may act for a person
// says who it is about, where they go back to, what the application could do
// and until when; the answer is shown on the way back; another account can be
// chosen; and an application that asks in a wrong way gets a page a person can
// read. Seen by the person in the browser an application opened. The older
// criteria of the same page (one answer, one browser, no frame) are
// issue_2745's, which run without a browser's Accept header as a program does.
//
// Wire forms: /oauth/consent takes a form of strings; /oauth/authorize a query
// of strings. No parameter admits a second form.

// open3532 opens an address in the flow's browser as a person does.
func open3532(t *testing.T, f *acc2745Flow, method, address string, form url.Values) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, address, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := f.browser.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, address, err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(body)
}

func says3532(t *testing.T, what, page string, wants ...string) {
	t.Helper()
	_, card, _ := strings.Cut(page, "<main")
	for _, want := range wants {
		if !strings.Contains(page, want) {
			t.Errorf("%s does not say %q:\n%.3000s", what, want, card)
		}
	}
}

// admin3532 calls an admin route of the test's own platform.
func admin3532(t *testing.T, p *acc2745Platform, method, path, body string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, p.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+acc2745Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	if out, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		t.Fatalf("%s %s: %d %.400s", method, path, res.StatusCode, out)
	}
}

func TestIssue3532_AnApplicationAsksAndThePersonReadsWhatItMeans(t *testing.T) {
	p := startAcc2745(t)

	t.Run("an account without a persona is told that it could do nothing", func(t *testing.T) {
		_, page := p.newFlow(t).signIn(t)
		says3532(t, "the question", page, "None at the moment, because your account has no access yet.")
	})

	// The analyst's role at the identity provider is dp_analyst.
	admin3532(t, p, http.MethodPost, "/api/v1/admin/personas",
		`{"name":"acc-3532","display_name":"Acceptance 3532","roles":["dp_analyst"],"allow_tools":["*"],"allow_connections":["acc-3532"]}`)
	admin3532(t, p, http.MethodPut, "/api/v1/admin/connection-instances/api/acc-3532",
		`{"description":"Acceptance 3532","config":{"base_url":"http://localhost:9282","auth_mode":"none","connection_name":"acc-3532"}}`)

	t.Run("the question says what the application could do", func(t *testing.T) {
		f := p.newFlow(t)
		res, page := f.signIn(t)
		oneCard(t, "the question", page)
		says3532(t, "the question", page, "Allow this application to access your account?", "Use another account", "The name was provided by the application and has not been verified.", "Read data in 1 connection",
			"Names of the connections", "30 days after its last use, or when an administrator removes it.", "This request expires after 10 minutes.")
		if !strings.HasPrefix(res.Header.Get("Refresh"), "48") {
			t.Errorf("the page does not load itself again after 8 minutes: %q", res.Header.Get("Refresh"))
		}
	})

	t.Run("the answer is shown on the way back", func(t *testing.T) {
		for decision, want := range map[string]struct{ heading, query string }{"allow": {"<h1>Access allowed</h1>", "code="}, "deny": {"<h1>Access not allowed</h1>", "error=access_denied"}} {
			f := p.newFlow(t)
			_, page := f.signIn(t)
			m := acc2745ConsentID.FindStringSubmatch(page)
			if m == nil {
				t.Fatalf("no question: %.400s", page)
			}
			res, answer := open3532(t, f, http.MethodPost, p.base+"/oauth/consent", url.Values{"consent_id": {m[1]}, "decision": {decision}})
			says3532(t, "the answer", answer, want.heading, "the program on this computer", "Continue")
			if on := res.Header.Get("Refresh"); !strings.Contains(on, f.redirect+"?") || !strings.Contains(on, want.query) || !strings.Contains(on, f.state) {
				t.Errorf("%s goes on to %q", decision, on)
			}
		}
	})

	t.Run("another account gives the question up", func(t *testing.T) {
		f := p.newFlow(t)
		_, page := f.signIn(t)
		m := acc2745ConsentID.FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("no question: %.400s", page)
		}
		// The identity provider counts whole seconds since the sign-in, and asks
		// again once there is one.
		time.Sleep(2 * time.Second)
		address := p.base + "/oauth/consent?consent_id=" + url.QueryEscape(m[1])
		res, form := open3532(t, f, http.MethodGet, address+"&account=other", nil)
		if !strings.Contains(form, "kc-form-login") || res.Request.URL.Query().Get("prompt") != "select_account" {
			t.Errorf("another account does not lead to the sign-in page: %s", res.Request.URL)
		}
		if res, _ := open3532(t, f, http.MethodGet, address, nil); res.StatusCode != http.StatusBadRequest {
			t.Errorf("the question that was given up is still open: %d", res.StatusCode)
		}
	})

	t.Run("a wrong request is a page for a person and JSON for a program", func(t *testing.T) {
		f := p.newFlow(t)
		address := p.base + "/oauth/authorize?response_type=code&client_id=" + url.QueryEscape(f.clientID) + "&redirect_uri=" + url.QueryEscape("https://elsewhere.test/callback")
		res, page := open3532(t, f, http.MethodGet, address, nil)
		if res.StatusCode != http.StatusBadRequest || strings.Contains(page, "elsewhere.test") {
			t.Errorf("a wrong address: %d, or repeated on the page", res.StatusCode)
		}
		oneCard(t, "the wrong request", page)
		says3532(t, "the wrong request", page, "The application was not connected", "invalid redirect address")
		program, err := http.Get(address) //nolint:noctx,gosec // a loopback call
		if err != nil {
			t.Fatal(err)
		}
		defer program.Body.Close() //nolint:errcheck // best-effort close after read
		if body, _ := io.ReadAll(program.Body); program.Header.Get("Content-Type") != "application/json" || !strings.Contains(string(body), "invalid redirect_uri") {
			t.Errorf("a program reads %s %s", program.Header.Get("Content-Type"), body)
		}
	})
}
