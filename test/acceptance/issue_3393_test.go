//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3393: the Branches page says what a branch would start from,
// finds a branch by name, person and state, and shows an outsider nothing.
//
// Wire forms: POST .../branches takes a JSON object of strings: name,
// description and from. GET .../branches/list takes q, sort and f.<field> as
// strings.

// branch3393 is a site and a branch of its dev.
func branch3393(t *testing.T, prefix string) (s, b *site2604) {
	t.Helper()
	s = site3378(t, prefix, map[string]string{"index.html": "<h1>Home</h1>", "prices.html": "<h1>Prices</h1>", "jobs.html": "<h1>Jobs</h1>"})
	b = &site2604{name: s.name + "-new", key: s.key}
	s.ok3378(t, s.key, http.MethodPost, "/branches", map[string]any{"name": b.name, "description": "Winter colors", "from": "dev"})
	t.Cleanup(func() { _, _ = rest2559(t, keyAdmin2604, http.MethodDelete, portal2559+"/"+b.name, nil) })
	return s, b
}

func TestIssue3393_ABranchIsPlannedStartedAndFound(t *testing.T) {
	s, b := branch3393(t, "acc3393-")
	if plan := s.ok3378(t, s.key, http.MethodGet, "/branches/plan?from=dev", nil); asInt(plan["release"]) != 1 {
		t.Errorf("what a branch would start from: %v", plan["_raw"])
	}
	s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodGet, "/branches/plan?from=prod", nil)
	for query, want := range map[string]int{"?q=winter": 1, "?f.state=open&sort=owner": 1, "?f.state=closed": 0} {
		got := s.ok3378(t, s.key, http.MethodGet, "/branches/list"+query, nil)
		if items := asList(got["items"]); len(items) != want || (want == 1 && items[0]["name"] != b.name) {
			t.Errorf("%s: %v", query, got["_raw"])
		}
	}
}

func TestIssue3393_SomebodyWithoutAccessIsToldOfNoBranch(t *testing.T) {
	s, _ := branch3393(t, "acc3393-")
	s.hidden3378(t, "/branches/list", "/branches/plan?from=dev")
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	s.no3378(t, keyPeer2604, http.StatusForbidden, http.MethodGet, "/branches/list", nil)
}
