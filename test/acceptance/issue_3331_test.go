//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3331: Approvals opens on what waits for the person, says in
// words what each request asks for, and counts only what they may see.
//
// Wire forms: GET /api/v1/portal/approvals/list takes part, q, f.*, sort, page
// and per_page in the query.

const approvals3331 = "/api/v1/portal/approvals/"

func TestIssue3331_ApprovalsOpenOnWhatWaitsForThePerson(t *testing.T) {
	admin, peer, analyst := connect(t), connectAs(t, devPeerAPIKey), connectAs(t, devAnalystKey)
	id := approval2907(t, admin, devPeerEmailAddr)
	row := func(c *client, query string) map[string]any {
		for _, item := range rows(t, c.got(approvals3331+"list?per_page=200"+query), "items") {
			if item["id"] == id {
				return item
			}
		}
		return nil
	}
	mine := row(peer, "")
	if mine == nil || mine["can_decide"] != true || mine["type"] != "call" || mine["requested_by"] != devAdminEmail2907 || asString(mine["asks"]) == "" {
		t.Fatalf("the approver's row: %s", asJSON(mine))
	}
	if row(admin, "&part=asked&f.status=pending&f.type=call") == nil {
		t.Error("the asker does not find it among what they asked for")
	}
	for _, part := range []string{"decide", "asked", "all"} {
		if row(analyst, "&part="+part) != nil {
			t.Errorf("a person it does not concern sees it in %s", part)
		}
	}
	if status, out := analyst.rest(http.MethodGet, approvals3331+id+"/page", http.NoBody); status != http.StatusNotFound {
		t.Errorf("and opens it: %d %v", status, out)
	}
	if out := peer.got(approvals3331 + "list?q=" + strings.Repeat("x", 30)); number2588(out["total"]) != 0 || out["parts"] == nil {
		t.Errorf("a search that finds nothing: %s", asJSON(out))
	}
}
