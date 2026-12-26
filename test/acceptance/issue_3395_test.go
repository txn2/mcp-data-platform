//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3395: the Traffic page says how many requests a site
// answered, against the time before, for the days a person chooses.
//
// Wire forms: GET .../traffic/figures takes range, from, to, environment and tz
// as strings in the query.

func TestIssue3395_RequestsAreCountedForTheTimeChosen(t *testing.T) {
	s, _ := trafficSite2647(t)
	deadline := time.Now().Add(trafficWait)
	for {
		got := s.ok3378(t, s.key, http.MethodGet, "/traffic/figures?range=1h&environment=prod", nil)
		total := asMap(got["total"])
		if classOf(total, "2xx") >= 50 && classOf(total, "4xx") >= 10 {
			// A site made just now has no hour before to compare with.
			if got["before"] != nil || got["not_compared"] != "too_new" || got["recording"] != true || len(asList(got["steps"])) == 0 || asInt(got["step_seconds"]) == 0 {
				t.Errorf("the figures: %v", got["_raw"])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the requests did not arrive within %s: %v", trafficWait, got["_raw"])
		}
		time.Sleep(5 * time.Second)
	}
	// Anyone opens it at its public domain, so anyone may read that
	// environment's numbers, and no other's.
	s.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodGet, "/traffic/figures?environment=dev", nil)
	newSite2604(t, keyOwner2604, "acc3395-").hidden3378(t, "/traffic/figures")
}

func TestIssue3395_TimeThatCannotBeShownIsRefusedWithASentence(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3395-")
	today, tomorrow := time.Now().UTC().Format(time.DateOnly), time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	if said := s.no3378(t, s.key, http.StatusBadRequest, http.MethodGet, "/traffic/figures?from="+tomorrow+"&to="+today, nil); !strings.Contains(said, "The end date is before the start date.") {
		t.Errorf("the days the wrong way round: %q", said)
	}
	if said := s.no3378(t, s.key, http.StatusBadRequest, http.MethodGet, "/traffic/figures?from=2020-01-01&to="+today, nil); !strings.Contains(said, "Statistics are available for the last 90 days") {
		t.Errorf("before the first number: %q", said)
	}
}
