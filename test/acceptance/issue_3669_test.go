//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Issue #3669: the widget Knowledge of Home reads the pages that people here
// changed, the last first. Those that come with the portal or a vendor are left
// out until they are asked for, and a page of a project is listed for its people.
//
// Wire forms: GET /api/v1/portal/knowledge-pages/list takes only, f.from (once
// and repeated), f.changed_by, f.project, sort, q and per_page in the query.

const pages3669 = pagesAPI + "/list?only=rows&per_page=20"

func TestIssue3669_ThePagesPeopleChangedWithoutThoseOfThePortal(t *testing.T) {
	c, reader, word := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), nonce("acc3669")
	a, b := c.page("Beta "+word, "First."), c.page("Alpha "+word, "Second.")
	const written = pages3669 + "&f.from=here&f.from=project"
	newest := rows(t, reader.got(written+"&sort=-updated"), "items")
	if len(newest) < 2 || newest[0]["id"] != b || newest[1]["id"] != a {
		t.Fatalf("the last changed are not first: %s", asJSON(newest))
	}
	for _, it := range newest {
		if from := asString(it["from"]); from != "here" && from != "project" {
			t.Errorf("%v comes from %s", it["title"], from)
		}
	}
	builtin := reader.got(pages3669 + "&f.from=builtin")
	if len(rows(t, builtin, "items")) == 0 || len(asMap(builtin["filters"])) != 0 {
		t.Fatalf("the portal's own pages, asked for: %s", asJSON(builtin))
	}
	for _, it := range rows(t, builtin, "items") {
		if it["updated_by"] != "" {
			t.Errorf("%v is said to be changed by %v", it["title"], it["updated_by"])
		}
	}
	for query, want := range map[string]string{
		"&sort=title&q=" + word:                                       b + " " + a,
		"&sort=-created&q=" + word:                                    b + " " + a,
		"&f.changed_by=" + devOwnerEmail + "&sort=-updated&q=" + word: b + " " + a,
		"&f.changed_by=" + devPeerEmailAddr + "&q=" + word:            "",
	} {
		if got := ids3349(t, reader.got(written+query)); got != want {
			t.Errorf("with %s: %q, want %q", query, got, want)
		}
	}
	if status, _ := reader.rest(http.MethodGet, pagesAPI+"/list?only=numbers", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a part there is not answers %d", status)
	}
}

func TestIssue3669_APageOfAProjectIsForItsPeople(t *testing.T) {
	w := newWork3259(t, "Pages 3669")
	id := page3323(t, w, "Tills "+w.key, "How they work.", "")
	ids := func(c *client, query string) []string {
		return strings.Fields(ids3349(t, c.got(pages3669+"&f.from=here&f.from=project&sort=-updated"+query)))
	}
	if !slices.Contains(ids(w.lead, "&f.project="+w.id), id) || !slices.Contains(ids(w.lead, ""), id) {
		t.Error("the Lead does not find the page of the project")
	}
	if slices.Contains(ids(w.outside, ""), id) || len(ids(w.outside, "&q="+w.key)) != 0 {
		t.Error("someone who is not on the project is told of its page")
	}
}
