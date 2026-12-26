//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Issue #3537: what a browser's window opens and cannot have is answered with
// a page; a program asking for the same gets what it always got.
//
// Wire forms: GETs with and without a browser's Accept header. No parameter
// admits a second form.
//
// The dev stack has no sign-in server of its own, so the criterion starts a
// platform that has one, as #2745's do.
func TestIssue3537_ABrowserGetsAPageAndAProgramItsAnswer(t *testing.T) {
	base := startAcc2745(t).base
	for name, path := range map[string]string{
		"an application that is not known": "/oauth/authorize?client_id=acc-3537&response_type=code&redirect_uri=http%3A%2F%2Flocalhost%2Fcb&code_challenge=x&code_challenge_method=S256",
		"a sign-in without its start":      "/oauth/callback?state=acc-3537&code=x",
	} {
		t.Run(name, func(t *testing.T) {
			status, header, page := page3289(t, base+path, "")
			if status < http.StatusBadRequest || !strings.HasPrefix(header.Get("Content-Type"), "text/html") {
				t.Fatalf("in a browser: %d %q\n%.400s", status, header.Get("Content-Type"), page)
			}
			oneCard(t, "the page", page)
			if !strings.HasPrefix(header.Get("Content-Security-Policy"), "default-src 'none'") {
				t.Errorf("the page's policy is %q", header.Get("Content-Security-Policy"))
			}
			got := endpointRequestWith(t, noRedirect, base, http.MethodGet, path, nil, "")
			var out map[string]any
			if err := json.Unmarshal([]byte(got.body), &out); err != nil || out["error"] == nil || got.status < http.StatusBadRequest {
				t.Errorf("for a program: %d %.300s, want an OAuth error as JSON", got.status, got.body)
			}
		})
	}
}

func TestIssue3537_AnAPIPathAnswersAProgramAsBefore(t *testing.T) {
	got := endpointRequest(t, baseURL(), http.MethodGet, "/api/v1/portal/assets", nil, "")
	if got.status != http.StatusUnauthorized || strings.Contains(got.body, "<html") || !json.Valid([]byte(got.body)) {
		t.Errorf("the API without a sign-in: %d %.300s", got.status, got.body)
	}
}
