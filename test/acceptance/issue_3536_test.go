//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3536: the people of an application are answered in its name, never in
// the platform's, told what they can do, and given no reason that helps
// somebody guessing. The page that lends an account for pictures names both
// accounts. The sign-in's own checks are issue_2878's and issue_3006's.
//
// Wire forms: the callback takes a query of strings; the page a form of
// strings. No parameter touched admits a second form.
func TestIssue3536_AFailedSignInIsAnsweredInTheApplicationsName(t *testing.T) {
	a := newApp2878(t, "acc3536-", []string{"dev"}, []string{"dev"})
	host := a.site.host("dev")
	auth, binder := begin2878(t, host)
	cb := atProvider2878(t, auth, emailDana2878)
	q := cb.Query()
	q.Set("state", q.Get("state")+"x")
	html := map[string]string{"Accept": "text/html", "Cookie": cookieBinder2878 + "=" + binder}
	r := onHost(t, host, http.MethodGet, cb.Path+"?"+q.Encode(), html, "")
	oneCard(t, "the refusal", r.body)
	if r.status != http.StatusBadRequest || !strings.Contains(r.body, "You are not signed in") || !strings.Contains(r.body, a.name) {
		t.Errorf("a tampered sign-in: %d\n%.900s", r.status, r.body)
	}
	for _, never := range []string{"@example.com", clientSecretDev, "code_verifier", "nonce"} {
		if strings.Contains(r.body, never) {
			t.Errorf("the refusal holds %q", never)
		}
	}
	if policy := r.header.Get("Content-Security-Policy"); !strings.HasPrefix(policy, "default-src 'none'") {
		t.Errorf("the refusal's policy is %q", policy)
	}
}

func TestIssue3536_APersonLendsTheirAccountKnowingly(t *testing.T) {
	a := newApp2878(t, "acc3536-lend-", []string{"dev"}, []string{"dev"})
	host := a.site.host("dev")
	in := signedIn2878(t, host, emailDana2878)
	cookies, page := confirmPage3006(t, host, in.session)
	oneCard(t, "the question", page.body)
	says3532(t, "the question", page.body, "Use this account for pictures of pages?", emailDana2878, emailPerson3006)
	if r := press3006(t, host, cookies, "cross-site", account3006(t, page)); r.status < http.StatusBadRequest {
		t.Errorf("a press from another site: %d", r.status)
	}
	done := press3006(t, host, cookies, "same-origin", account3006(t, page))
	oneCard(t, "the answer", done.body)
	says3532(t, "the answer", done.body, "Pictures use this account now")
}
