//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3453: an administrator finds every domain of the platform,
// adds one to a site, and removes it with a way back.
//
// Wire forms: GET /api/v1/admin/sites/domains/list takes q, sort, view and
// f.<field> as strings; POST /add takes a JSON object: hostname, site and
// environment as strings and public as a boolean; /remove takes no body.

const admin3453 = "/api/v1/admin/sites/domains"

func list3453(t *testing.T, query string) map[string]any {
	t.Helper()
	status, got := rest2559(t, keyAdmin2604, http.MethodGet, admin3453+"/list?"+query, nil)
	want2559(t, "listing the domains", status, http.StatusOK, got)
	return got
}

func TestIssue3453_AnAdministratorFindsAddsAndRemovesADomain(t *testing.T) {
	s := site3378(t, "acc3453-", map[string]string{"index.html": "<h1>One</h1>"})
	host := s.name + ".example.test"
	status, added := rest2559(t, keyAdmin2604, http.MethodPost, admin3453+"/add", map[string]any{"hostname": host, "site": s.name, "environment": "prod", "public": true})
	want2559(t, "adding it", status, http.StatusCreated, added)
	find := func() map[string]any {
		return find3378(asList(list3453(t, "q="+url.QueryEscape(host)+"&f.access=anyone&f.added=24h")["items"]), "hostname", host)
	}
	if row := find(); row == nil || row["environment"] != "prod" || row["access"] != "anyone" {
		t.Fatalf("the domain: %v", row)
	}
	if asInt(list3453(t, "sort=added_by")["domains"]) == 0 || asInt(list3453(t, "view=addresses")["total"]) == 0 {
		t.Error("the numbers above the list")
	}
	status, removed := rest2559(t, keyAdmin2604, http.MethodPost, admin3453+"/"+host+"/remove", nil)
	want2559(t, "removing it", status, http.StatusOK, removed)
	if find() != nil {
		t.Error("it is still listed")
	}
	undone3378(t, keyAdmin2604, removed)
	if find() == nil {
		t.Error("undo did not bring it back")
	}
}

func TestIssue3453_ThePageIsForAdministrators(t *testing.T) {
	for _, path := range []string{"/list", "/check?hostname=www.example.test"} {
		if status, got := rest2559(t, keyOwner2604, http.MethodGet, admin3453+path, nil); status != http.StatusForbidden {
			t.Errorf("%s for a member: %d %v", path, status, got["_raw"])
		}
	}
	if status, _ := rest2559(t, keyOwner2604, http.MethodPost, admin3453+"/add", map[string]any{"hostname": "x.example.test", "site": "x", "environment": "prod"}); status != http.StatusForbidden {
		t.Errorf("a member adds one: %d", status)
	}
}
