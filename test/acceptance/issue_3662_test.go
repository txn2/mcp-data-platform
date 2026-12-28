//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3662: the widget Sites shared with you reads GET
// /api/v1/portal/shared-sites, which names the shared environment alone (#2718,
// whose criteria hold it). An environment taken offline says so there with its
// managers' message, which the widget draws in place of a link and leaves out
// when offline sites are off (ui/src/pages/home/widgets/shared_sites.test.tsx).
//
// Wire forms: GET /api/v1/portal/shared-sites takes no parameters; an
// environment is taken offline with PUT
// /api/v1/portal/sites/{site}/environments/{env} and a JSON object {status:
// "offline", message: string}, both strings.

// TestIssue3662_AnOfflineSiteSaysSoWithItsMessage: prod of a site is shared
// with a person from outside and taken offline with a message. They are told
// both, and of no other environment.
func TestIssue3662_AnOfflineSiteSaysSoWithItsMessage(t *testing.T) {
	const message = "Back on Monday. We are moving to the new schedule."
	admin := connect(t)
	p := newPersona2290(t, admin, "sites-3662", map[string]any{"external": true})
	person := newPerson2290(t, admin, p, "sites3662")
	stranger := newPerson2290(t, admin, p, "stranger3662")
	s := newSite2604(t, keyAdmin2604, "acc3662-")
	s.share(t, keyAdmin2604, map[string]any{"email": person.email, "level": "view", "environments": []string{"prod"}})

	listed := func(who externalSession) []map[string]any {
		t.Helper()
		status, body := who.do(t, http.MethodGet, "/api/v1/portal/shared-sites", nil)
		if status != http.StatusOK {
			t.Fatalf("GET shared-sites: %d %v", status, body)
		}
		var mine []map[string]any
		for _, e := range asList(body["environments"]) {
			if e["site"] == s.name {
				mine = append(mine, e)
			}
		}
		return mine
	}
	if got := listed(person); len(got) != 1 || got[0]["environment"] != "prod" || got[0]["online"] != true {
		t.Fatalf("while it is online: %v; want prod alone, online", got)
	}
	s.setEnv(t, keyAdmin2604, "prod", map[string]any{"status": "offline", "message": message})
	if got := listed(person); len(got) != 1 || got[0]["online"] != false || got[0]["message"] != message {
		t.Errorf("after it was taken offline: %v; want offline with its message", got)
	}
	if got := listed(stranger); len(got) != 0 {
		t.Errorf("a person it is not shared with is told of %v", got)
	}
}
