//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3517: a pages domain is looked up before it is saved, and a limit on
// old releases says what it deletes.
//
// Wire forms: POST /api/v1/admin/settings/sites/check-domain takes {"domain"};
// GET .../sites/keep-preview takes keep as a number.

func TestIssue3517_TheDomainAndTheReleasesBeforeASave(t *testing.T) {
	const path = "/api/v1/admin/settings/sites"
	c := connect(t)
	status, out := c.rest(http.MethodPost, path+"/check-domain", jsonBody(t, map[string]any{"domain": "pages.invalid"}))
	if status != http.StatusOK || out["state"] != "nowhere" || !strings.Contains(asString(out["says"]), "No DNS record found for subdomains") {
		t.Errorf("a domain nobody has: %d %v", status, out)
	}
	if status, out := c.rest(http.MethodPost, path+"/check-domain", jsonBody(t, map[string]any{"domain": "not a domain"})); status != http.StatusBadRequest {
		t.Errorf("what is no domain: %d %v", status, out)
	}
	few, many := c.got(path+"/keep-preview?keep=1"), c.got(path+"/keep-preview?keep=100000")
	if many["releases"] != float64(0) || asFloat3517(few["releases"]) < 0 {
		t.Errorf("a limit nothing reaches deletes %v, one release kept %v", many, few)
	}
	if status, _ := c.rest(http.MethodGet, path+"/keep-preview?keep=-1", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a negative limit answered %d", status)
	}
	onlyAdministrators(t, path+"/keep-preview?keep=1")
	if _, ok := facts3502(c, "sites")["sites"].(float64); !ok {
		t.Error("the section does not say how many sites there are")
	}
}

func asFloat3517(v any) float64 {
	n, ok := v.(float64)
	if !ok {
		return -1
	}
	return n
}
