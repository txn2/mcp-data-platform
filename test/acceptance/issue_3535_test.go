//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #3535: a site that does not open says why on a page of the platform,
// names neither the site nor its owner to somebody without access, and lets
// them ask. A site that is closed says so, and until when.
//
// Wire forms: the site's own pages take a form of strings; an environment takes
// strings and an RFC 3339 time. No parameter touched admits a second form.
func TestIssue3535_SomeoneWithoutAccessAsksForIt(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3535-")
	s.publish(t, s.key, marker2604)
	host := s.host("dev")
	cookie := handoffOn2559(t, host, browserSignIn(t, baseURL(), emailKCAnalyst, passKCAnalyst))
	browser := withCookie2559(cookie)
	browser["Accept"], browser["Sec-Fetch-Site"], browser["Content-Type"] = "text/html", "same-origin", "application/x-www-form-urlencoded"

	refused := onHost(t, host, http.MethodGet, "/plans", browser, "")
	oneCard(t, "the refusal", refused.body)
	if refused.status != http.StatusForbidden || !strings.Contains(refused.body, "You cannot open this site") || !strings.Contains(refused.body, emailKCAnalyst) {
		t.Fatalf("someone without access: %d\n%.900s", refused.status, refused.body)
	}
	if strings.Contains(refused.body, devOwnerEmail) || strings.Contains(refused.body, marker2604) {
		t.Error("the refusal names the owner or holds the site's content")
	}
	action := between2517(refused.body, `<form method="post" action="`, `"`)
	if action == "" {
		t.Fatalf("the refusal offers no way to ask:\n%.1500s", refused.body)
	}
	sent := onHost(t, host, http.MethodPost, action, browser, "path=%2Fplans&message=For+the+review")
	if at := sent.header.Get("Location"); at != "" {
		sent = onHost(t, host, http.MethodGet, at, browser, "")
	}
	if !strings.Contains(sent.body, "Your request was sent") && !strings.Contains(sent.body, "You have asked for access") {
		t.Fatalf("asking: %d\n%.900s", sent.status, sent.body)
	}
	if again := onHost(t, host, http.MethodGet, "/plans", browser, ""); !strings.Contains(again.body, "You have asked for access") {
		t.Errorf("opened again: %d\n%.900s", again.status, again.body)
	}

	browser["Sec-Fetch-Site"] = "cross-site"
	if forged := onHost(t, host, http.MethodPost, action, browser, "path=%2F"); forged.status != http.StatusForbidden {
		t.Errorf("a request sent from another site: %d, want 403", forged.status)
	}
}

func TestIssue3535_AClosedSiteSaysUntilWhen(t *testing.T) {
	s := newSite2604(t, keyAdmin2604, "acc3535-shut-")
	s.publish(t, s.key, marker2604)
	s.promote(t, "dev", "prod") // dev is always online
	host := s.host("prod")
	cookie := signIn2604(t, host, emailAdminKC2604, passAdminKC2604)
	// Noon of tomorrow, whatever the hour is now.
	back := time.Now().UTC().Truncate(24 * time.Hour).Add(36 * time.Hour).Format(time.RFC3339)
	s.setEnv(t, s.key, "prod", map[string]any{"status": "offline", "message": "We are moving <b>shelves</b>", "back_at": back})
	shut := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, host, http.MethodGet, "/", withCookie2559(cookie), "")
		return r, r.status == http.StatusServiceUnavailable
	})
	oneCard(t, "the closed site", shut.body)
	says3532(t, "the closed site", shut.body, s.name+" is closed for now", "We are moving &lt;b&gt;shelves&lt;/b&gt;", "Expected back tomorrow at 12:00 PM")
}

func TestIssue3535_AnAddressWithoutASite(t *testing.T) {
	r := onHost(t, "acc3535-nothing."+pagesDomain2517, http.MethodGet, "/", map[string]string{"Accept": "text/html"}, "")
	oneCard(t, "no site", r.body)
	if r.status != http.StatusNotFound || !strings.Contains(r.body, "There is no site here") {
		t.Errorf("an address without a site: %d\n%.600s", r.status, r.body)
	}
}
