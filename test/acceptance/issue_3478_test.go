//go:build integration

package acceptance

import (
	"io"
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3478: the page a sign-in at a service comes back to says what
// happened in words a person reads, and leads back to the connection.
//
// Wire forms: the callback takes a query of strings, as a service sends it.

func TestIssue3478_ASignInThatWasRefusedThere(t *testing.T) {
	c := connect(t)
	name := c.connected("api", "acc3478", with(fixtureConnectionConfig("acc3478", ""), map[string]any{
		"auth_mode": "oauth", "oauth_grant": "authorization_code", "oauth_authorization_url": "http://localhost:9/authorize", "oauth_token_url": "http://localhost:9/token",
		"oauth_client_id": "portal", "oauth_client_secret": "secret-of-3478",
	}))
	status, started := c.rest(http.MethodPost, "/api/v1/admin/connections/api/"+name+"/oauth-start", jsonBody(t, map[string]any{"own_window": true}))
	if status != http.StatusOK {
		t.Fatalf("starting the sign-in: %d %v", status, started)
	}
	state, _ := started["state"].(string)
	back := func(query url.Values) (int, string) {
		res, err := http.Get(baseURL() + "/api/v1/admin/oauth/callback?" + query.Encode()) //nolint:noctx,gosec // a loopback call
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close() //nolint:errcheck // best-effort close after read
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	status, page := back(url.Values{"state": {state}, "error": {"access_denied"}, "error_description": {"<b>No</b>"}})
	if status != http.StatusBadRequest {
		t.Errorf("a refusal answers %d", status)
	}
	for _, want := range []string{"Sign-in was not completed", name, "The connection has not been changed.", "You can also close this window."} {
		if !containsAny(page, want) {
			t.Errorf("the page does not say %q: %.900s", want, page)
		}
	}
	if containsAny(page, "<b>No</b>") || containsAny(page, "secret-of-3478") {
		t.Error("the page repeats the service's markup, or a secret")
	}
	if _, page = back(url.Values{"state": {state}, "code": {"x"}}); !containsAny(page, "This sign-in is no longer valid") {
		t.Errorf("the same sign-in twice: %.600s", page)
	}
	// A person who says no has cancelled it; nothing failed.
	history := "/api/v1/admin/connections/api/" + name + "/sign-in-history"
	waitFor(t, "the cancelled sign-in in the history", func() (bool, string) {
		out := c.got(history + "?q=access_denied")
		items := rows(t, out, "items")
		return len(items) == 1 && items[0]["type"] == "connect_canceled", asJSONString(t, out)
	})
	if out := c.got(history + "?f.kind=failed"); len(listIn(out["items"])) != 0 {
		t.Errorf("a cancelled sign-in is listed as a failed one: %v", out)
	}
}
