//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3311: Sessions lists the person's own sessions, found by what
// was done in them; an administrator's list holds everyone's.
//
// Wire forms: GET .../sessions/list takes q, f.* , sort, page and per_page in
// the query.

// session3311 is c's session in a list, once it is there.
func session3311(t *testing.T, reader *client, list, id string) map[string]any {
	t.Helper()
	var found map[string]any
	waitFor(t, "the session in "+list, func() (bool, string) {
		out := reader.got(list)
		for _, item := range rows(t, out, "items") {
			if item["id"] == id {
				found = item
				return true, ""
			}
		}
		return false, fmt.Sprint(out)
	})
	return found
}

func TestIssue3311_ASessionIsFoundByWhatWasDoneInIt(t *testing.T) {
	admin, c, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	word := endpointName("acc3311")
	// A session is called by the first purpose stated in it, and the suite's
	// own search was the first of c's: the test begins another.
	first := c.sessionID
	c.sessionID = ""
	if c.sessionID = asString(c.call("platform_info", nil)["session_id"]); c.sessionID == "" || c.sessionID == first {
		t.Fatalf("platform_info began no new session: %q", c.sessionID)
	}
	c.call("search", map[string]any{"intent": "stores", "limit": 1, "purpose": "Counting the " + word + " stores"})
	query := "sessions/list?f.at=24h&q=" + url.QueryEscape(word)
	row := session3311(t, c, "/api/v1/portal/"+query, c.sessionID)
	if row["person"] != devOwnerEmail || row["kind"] != "agent" || number2588(row["calls"]) < 1 || asString(row["title"]) == "" {
		t.Errorf("the row: %s", asJSON(row))
	}
	session3311(t, admin, "/api/v1/admin/"+query+"&f.person="+devOwnerEmail+"&sort=person", c.sessionID)
	if total := number2588(peer.got("/api/v1/portal/" + query)["total"]); total != 0 {
		t.Errorf("another person counts %d", total)
	}
	if status, _ := peer.rest(http.MethodGet, "/api/v1/admin/"+query, http.NoBody); status != http.StatusForbidden {
		t.Errorf("a member reads everyone's sessions: %d", status)
	}
}
