//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3114: the platform checks the certificate each domain
// serves, shows it on the site's Domains tab and Admin > Domains, lets whoever
// can edit the site check again at most once a minute, and never connects to
// a name that resolves to a private address or is an internal name.
//
// Wire forms: manage_site takes command and hostname as strings, sent as
// literal tools/call params, with and without hostname. The portal check
// route takes no body; the portal site and admin domains routes are GETs.
// On the dev stack no domain resolves to a public address, so the states
// reached through the real surface are private (an internal *.internal name,
// never connected to) and not_served (a name under .example.test, which does
// not resolve); issued and expiring are proved by the sitecert unit tests
// against a local TLS server.

const cert3114Wait = 30 * time.Second

// ipLike matches an IPv4 or IPv6 address written in text.
var ipLike3114 = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b|\[?[0-9a-fA-F]{0,4}(:[0-9a-fA-F]{0,4}){2,}\]?`)

type site3114 struct {
	*site2559
	private, unresolved string
}

func newSite3114(t *testing.T) *site3114 {
	t.Helper()
	s := &site3114{site2559: newSite2559(t, keyEngineer2559)}
	stamp := unique1579()
	s.private = "acc3114-" + stamp + ".internal"
	s.unresolved = "acc3114-" + stamp + ".example.test"
	for _, h := range []string{s.private, s.unresolved} {
		status, got := rest2559(t, keyEngineer2559, http.MethodPost, s.path("/domains"), map[string]any{"hostname": h, "environment": "prod"})
		want2559(t, "adding "+h, status, http.StatusCreated, got)
	}
	return s
}

// certOf polls the site's page until host carries a certificate, and returns it.
func (s *site3114) certOf(t *testing.T, host string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(cert3114Wait)
	for {
		status, got := rest2559(t, keyEngineer2559, http.MethodGet, s.path(""), nil)
		want2559(t, "reading the site", status, http.StatusOK, got)
		if c := certIn3114(got["domains"], host); c != nil {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s carried no certificate within %s: %v", host, cert3114Wait, got["domains"])
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// certIn3114 is host's certificate in a list of domains or addresses.
func certIn3114(list any, host string) map[string]any {
	items, _ := list.([]any)
	for _, it := range items {
		d, _ := it.(map[string]any)
		if d["hostname"] == host {
			c, _ := d["certificate"].(map[string]any)
			return c
		}
	}
	return nil
}

// TestIssue3114_ADomainAddedIsCheckedAndAPrivateNameGetsNoConnection: a domain
// added is checked without anyone asking; an internal name is private with no
// address and no error, and a name that does not resolve is not_served with
// a fixed sentence that names no address, the resolver's or the platform's.
func TestIssue3114_ADomainAddedIsCheckedAndAPrivateNameGetsNoConnection(t *testing.T) {
	s := newSite3114(t)
	priv := s.certOf(t, s.private)
	if priv["state"] != "private" {
		t.Errorf("%s answered %v, want private", s.private, priv)
	}
	if addrs, _ := priv["addresses"].([]any); len(addrs) != 0 || priv["last_error"] != nil || priv["issuer"] != nil {
		t.Errorf("an internal name was looked up or connected to: %v", priv)
	}
	if priv["checked_at"] == nil {
		t.Errorf("no checked_at: %v", priv)
	}

	gone := s.certOf(t, s.unresolved)
	if gone["state"] != "not_served" {
		t.Errorf("%s answered %v, want not_served", s.unresolved, gone)
	}
	msg, _ := gone["last_error"].(string)
	if msg != "the name does not resolve" && msg != "the name could not be resolved" {
		t.Errorf("last_error %q is not one of the fixed sentences", msg)
	}
	if ipLike3114.MatchString(msg) {
		t.Errorf("last_error names an address: %q", msg)
	}
}

// TestIssue3114_CheckAgainIsOnceAMinuteForWhoeverCanEditTheSite: the portal
// route checks at once and moves checked_at; a second within a minute answers
// the last result with checked false and next_check_at; manage_site domains
// with hostname answers the same; someone who only views the site, or does
// not see it, is refused and the certificate is untouched.
func TestIssue3114_CheckAgainIsOnceAMinuteForWhoeverCanEditTheSite(t *testing.T) {
	s := newSite3114(t)
	before := s.certOf(t, s.private)
	time.Sleep(1100 * time.Millisecond) // checked_at is to the second in the answer's precision at worst
	route := s.path("/domains/" + s.private + "/check")

	status, first := rest2559(t, keyEngineer2559, http.MethodPost, route, nil)
	want2559(t, "check again", status, http.StatusOK, first)
	if first["checked"] != true {
		t.Fatalf("the first check answered %v", first["_raw"])
	}
	cert, _ := first["certificate"].(map[string]any)
	if cert["state"] != "private" || cert["checked_at"] == before["checked_at"] {
		t.Errorf("the check did not move checked_at: before %v, after %v", before["checked_at"], cert["checked_at"])
	}

	status, second := rest2559(t, keyEngineer2559, http.MethodPost, route, nil)
	want2559(t, "a second check", status, http.StatusOK, second)
	if second["checked"] != false || second["next_check_at"] == nil {
		t.Errorf("a second check within a minute answered %v", second["_raw"])
	}
	again, _ := second["certificate"].(map[string]any)
	if again["checked_at"] != cert["checked_at"] {
		t.Errorf("a held check moved checked_at: %v then %v", cert["checked_at"], again["checked_at"])
	}

	owner := connectAs(t, devOwnerAPIKey)
	viaTool := owner.call("manage_site", map[string]any{"command": "domains", "hostname": s.private})
	if viaTool["checked"] != false || viaTool["next_check_at"] == nil {
		t.Errorf("manage_site domains hostname answered %v", viaTool)
	}
	listed := owner.call("manage_site", map[string]any{"command": "domains"})
	if c := certIn3114(listed["domains"], s.private); c == nil || c["state"] != "private" {
		t.Errorf("manage_site domains did not carry the certificate: %v", listed["domains"])
	}

	peer := connectAs(t, devPeerAPIKey)
	if status, got := rest2559(t, keyDirector2559, http.MethodPost, route, nil); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("someone who does not see the site checked: %d %v", status, got["_raw"])
	}
	theirs := peer.call("manage_site", map[string]any{"command": "domains"})
	if c := certIn3114(theirs["domains"], s.private); c != nil {
		t.Errorf("someone who cannot edit the site read what its domain resolves to: %v", c)
	}

	s.grant(t, keyEngineer2559, devPeerEmailAddr, "view")
	if status, got := rest2559(t, keyDirector2559, http.MethodPost, route, nil); status != http.StatusForbidden {
		t.Errorf("a viewer checked again: %d %v", status, got["_raw"])
	}
	status, viewed := rest2559(t, keyDirector2559, http.MethodGet, s.path(""), nil)
	want2559(t, "a viewer reading the site", status, http.StatusOK, viewed)
	if c := certIn3114(viewed["domains"], s.private); c == nil || c["state"] != "private" {
		t.Errorf("a viewer does not see the certificate on the site's page: %v", viewed["domains"])
	}
	if c := certIn3114(viewed["domains"], s.unresolved); c != nil {
		if addrs, _ := c["addresses"].([]any); len(addrs) != 0 || c["expected"] != nil {
			t.Errorf("a viewer read what the name resolves to: %v", c)
		}
	}
	res, text, err := peer.callRaw("manage_site", map[string]any{"command": "domains", "hostname": s.private})
	if err == nil && !res.IsError {
		t.Errorf("a viewer's manage_site domains hostname was not refused: %s", text)
	}
	if after := s.certOf(t, s.private); after["checked_at"] != cert["checked_at"] {
		t.Errorf("a refused check moved checked_at: %v then %v", cert["checked_at"], after["checked_at"])
	}
}

// TestIssue3114_AdminDomainsCarriesEachCertificate: Admin > Domains lists the
// certificate beside every domain, and the platform's own pages addresses
// carry none.
func TestIssue3114_AdminDomainsCarriesEachCertificate(t *testing.T) {
	s := newSite3114(t)
	s.certOf(t, s.unresolved)
	status, got := rest2559(t, keyAdmin2559, http.MethodGet, "/api/v1/admin/sites/domains", nil)
	want2559(t, "the admin domains list", status, http.StatusOK, got)
	if c := certIn3114(got["addresses"], s.unresolved); c == nil || c["state"] != "not_served" {
		t.Errorf("Admin > Domains carried %v for %s", c, s.unresolved)
	}
	raw, _ := json.Marshal(got["addresses"])
	for _, a := range got["addresses"].([]any) {
		m, _ := a.(map[string]any)
		if m["kind"] == "site_address" && m["certificate"] != nil {
			t.Errorf("a pages address carried a certificate: %v", m)
		}
	}
	if !strings.Contains(string(raw), s.private) {
		t.Errorf("Admin > Domains does not list %s", s.private)
	}
}
