//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #3315: the Projects list says who leads each project, how many
// people it has and how much of its work is open and late, a page at a time; its
// filters count the projects of each value, attributes among them. The page is
// drawn in the portal's own tests; these criteria call the routes it reads.
//
// Wire forms: GET /api/v1/portal/projects/list takes q, sort, page, per_page and
// repeated f.<filter> parameters in the query; POST /api/v1/portal/projects takes a
// JSON object of strings.

// listed3315 is the projects c finds in the list.
func listed3315(t *testing.T, c *client, query url.Values) (page map[string]any, items []map[string]any) {
	t.Helper()
	page = c.got("/api/v1/portal/projects/list?" + query.Encode())
	return page, rows(t, page, "items")
}

// count3315 is what a filter's value says it would show, -1 when it is not offered.
func count3315(page map[string]any, filter, value string) int {
	for _, v := range asList(asMap(page["filters"])[filter]) {
		if v["value"] == value {
			return number2588(v["count"])
		}
	}
	return -1
}

func TestIssue3315_TheListSaysWhoLeadsAndWhatIsLate(t *testing.T) {
	w := newWork3259(t, "Harbor")
	w.member(t, emailPeer2892, "member")
	w.item(t, map[string]any{"title": "Order the tills", "due": "2026-01-05"})
	w.item(t, map[string]any{"title": "Copy the keys"})
	page, items := listed3315(t, w.lead, url.Values{"q": {w.key}})
	if len(items) != 1 {
		t.Fatalf("the project by its key: %v", page)
	}
	it := items[0]
	leads := rows(t, it, "leads")
	if len(leads) != 1 || leads[0]["email"] != devOwnerEmail || number2588(it["people"]) != 2 || number2588(it["open"]) != 2 || number2588(it["late"]) != 1 {
		t.Errorf("the row: %v", it)
	}
	if got := count3315(page, "late", "yes"); got != 1 {
		t.Errorf("projects with late work = %d, want 1", got)
	}
	if page, items := listed3315(t, w.outside, url.Values{"q": {w.key}}); len(items) != 0 || number2588(page["total"]) != 0 {
		t.Errorf("someone on no team is shown or counts it: %v", page)
	}
}

func TestIssue3315_AnAttributeIsAFilterWithItsNumbers(t *testing.T) {
	g := newGroup3156(t)
	g.project(t, "First "+g.stamp, "", map[string]any{"billing-code": "A-" + g.stamp})
	g.project(t, "Second "+g.stamp, "", map[string]any{"billing-code": "A-" + g.stamp})
	g.project(t, "Third "+g.stamp, "", nil)
	filter := "a:" + g.at("billing-code")
	page, items := listed3315(t, g.lead, url.Values{"q": {g.stamp}})
	if len(items) != 3 || count3315(page, filter, "A-"+g.stamp) != 2 || count3315(page, filter, "") != 1 {
		t.Errorf("the values in use: %v", asMap(page["filters"])[filter])
	}
	if _, items := listed3315(t, g.lead, url.Values{"q": {g.stamp}, "f." + filter: {""}}); len(items) != 1 {
		t.Errorf("the ones not filled in: %v", items)
	}
	paged, items := listed3315(t, g.lead, url.Values{"q": {g.stamp}, "sort": {"-name"}, "per_page": {"2"}, "page": {"2"}})
	if len(items) != 1 || number2588(paged["total"]) != 3 || !strings.HasPrefix(asString(items[0]["name"]), "First") {
		t.Errorf("the second page of two: %v", items)
	}
}

func TestIssue3315_ADescriptionHasALimit(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	status, out := c.rest(http.MethodPost, "/api/v1/portal/projects", jsonBody(t, map[string]any{"name": "Too much " + unique1579(), "description": strings.Repeat("é", 1001)}))
	if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "1000") && !strings.Contains(asString(out["detail"]), "1,000") {
		t.Errorf("a description of 1,001 letters: %d %v", status, out)
	}
}
