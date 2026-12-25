//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3386: a list of old addresses is checked against an
// environment, and those that lead nowhere get a redirect.
//
// Wire forms: POST .../addresses/check takes text as one string, of lines and
// of a sitemap. POST .../addresses/redirects takes base as a number and
// redirects as a list of {address, to}.

func check3386(t *testing.T, s *site2604, text string) map[string]any {
	t.Helper()
	job := s.job3378(t, s.key, "/environments/dev/addresses/check", map[string]any{"text": text})
	if job["status"] != "done" {
		t.Fatalf("the check ended %v", job["_raw"])
	}
	s.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodGet, "/jobs/"+asString(job["id"]), nil)
	return asMap(job["result"])
}

func TestIssue3386_AddressesOfTheOldSiteAreCheckedAndRedirected(t *testing.T) {
	s := site3378(t, "acc3386-", map[string]string{"index.html": "<h1>Home</h1>", "opening-hours.html": "<h1>Hours</h1>", "logo.svg": "<svg/>", "_redirects": "/old /opening-hours 301\n"})
	text := "https://www.example.org/Opening_Hours.php\n/\n/logo.svg\n/old\n/old\n/none"
	got := check3386(t, s, text)
	counts := asMap(got["counts"])
	if asInt(got["repeated"]) != 1 || asInt(counts["page"]) != 1 || asInt(counts["file"]) != 1 || asInt(counts["redirect"]) != 1 || asInt(counts["not_found"]) != 2 {
		t.Fatalf("what the addresses answer: %v", got)
	}
	if first := asList(got["items"])[0]; first["similar"] != "/opening-hours" {
		t.Errorf("no page is offered for %v", first)
	}
	added := s.ok3378(t, s.key, http.MethodPost, "/addresses/redirects", map[string]any{"base": got["release"], "redirects": []map[string]string{
		{"address": "https://www.example.org/Opening_Hours.php", "to": "/opening-hours"}, {"address": "/none", "to": "/"},
	}})
	if asInt(added["redirects"]) != 2 {
		t.Errorf("added: %v", added["_raw"])
	}
	if n := asInt(asMap(check3386(t, s, text)["counts"])["not_found"]); n != 0 {
		t.Errorf("%d addresses still lead nowhere", n)
	}
	undone3378(t, s.key, added)
	if n := asInt(asMap(check3386(t, s, text)["counts"])["not_found"]); n != 2 {
		t.Errorf("after undo %d addresses lead nowhere", n)
	}
}

func TestIssue3386_ASitemapIsReadAsAddresses(t *testing.T) {
	s := site3378(t, "acc3386-", map[string]string{"index.html": "<h1>Home</h1>"})
	got := check3386(t, s, "<urlset><url><loc>https://www.example.org/</loc></url><url><loc>https://www.example.org/a</loc></url></urlset>")
	if got["sitemap"] != true || len(asList(got["items"])) != 2 {
		t.Errorf("a sitemap: %v", got)
	}
	if said := s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodPost, "/environments/dev/addresses/check", map[string]any{"text": "\n"}); said != "Paste at least one address." {
		t.Errorf("nothing to check: %q", said)
	}
	s.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodPost, "/environments/dev/addresses/check", map[string]any{"text": "/"})
}
