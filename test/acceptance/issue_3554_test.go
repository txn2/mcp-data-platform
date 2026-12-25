//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3554: a site's domain is private unless it is made public,
// as both Domains pages now say in one shared sentence. The sentence on both
// pages is the vitest case of ui/src/pages/sites/domains/domains.test.tsx
// and allDomains/allDomains.test.tsx beside it;
// this criterion holds the platform to it: a domain added with nothing said
// about who opens it is private on the site and in the administrators' list.
//
// Wire forms: POST /api/v1/portal/sites/{name}/domains takes a JSON object of
// hostname and environment strings; GET /api/v1/admin/sites/domains and GET
// /api/v1/portal/sites/{name} take no parameters.

func TestIssue3554_ANewDomainIsPrivate(t *testing.T) {
	admin := connect(t)
	site := newSite2604(t, keyAdmin2604, "acc3554-")
	host := "acc3554-" + unique1579() + ".example.test"
	if status, out := admin.rest(http.MethodPost, site.path("/domains"), jsonBody(t, map[string]any{"hostname": host, "environment": "prod"})); status != http.StatusCreated {
		t.Fatalf("adding a domain: %d %v", status, out)
	}
	for page, at := range map[string]struct{ path, list string }{
		"the site's Domains": {site.path(""), "domains"}, "Admin > Domains": {"/api/v1/admin/sites/domains", "addresses"},
	} {
		_, out := admin.rest(http.MethodGet, at.path, http.NoBody)
		listed := false
		for _, d := range listOf(out, at.list) {
			if d["hostname"] == host {
				listed = true
				if d["public"] == true { // left out when it is not
					t.Errorf("%s: a domain nobody made public is %v", page, d)
				}
			}
		}
		if !listed {
			t.Errorf("%s does not list the new domain", page)
		}
	}
}
