//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// Acceptance for #3663: the Projects widget of Home lists the projects a person
// is on, the one they opened last first, with the numbers of the Projects page.
// The widget is drawn in the portal's own tests; these criteria call the list it
// reads, with the queries it sends.
//
// Wire forms: GET /api/v1/portal/projects/list takes repeated f.status and
// f.role, sort and per_page in its query; POST /api/v1/portal/recents takes a
// JSON object {kind, id}, both strings.

// mine3663 is what the widget asks for "Projects you are on".
func mine3663(more url.Values) url.Values {
	query := url.Values{"f.status": {"active"}, "f.role": {"lead", "member", "viewer"}, "sort": {"-opened"}, "per_page": {"20"}}
	for name, values := range more {
		query[name] = values
	}
	return query
}

// at3663 is where each project stands in the answer, -1 for one that is not in it.
func at3663(items []map[string]any, ids ...string) []int {
	out := make([]int, len(ids))
	for i, id := range ids {
		out[i] = slices.IndexFunc(items, func(row map[string]any) bool { return row["id"] == id })
	}
	return out
}

func open3663(t *testing.T, c *client, project string) {
	t.Helper()
	if status, out := c.rest(http.MethodPost, "/api/v1/portal/recents", jsonBody(t, map[string]any{"kind": "project", "id": project})); status >= http.StatusMultipleChoices {
		t.Fatalf("opening a project: %d %v", status, out)
	}
}

func TestIssue3663_TheLastOpenedIsFirstAndIsThePersonsOwn(t *testing.T) {
	first, second := newWork3259(t, "First 3663"), newWork3259(t, "Second 3663")
	first.member(t, emailPeer2892, "member")
	second.member(t, emailPeer2892, "viewer")
	open3663(t, first.lead, second.id)
	open3663(t, first.lead, first.id)
	_, items := listed3315(t, first.lead, mine3663(nil))
	if at := at3663(items, first.id, second.id); !slices.Equal(at, []int{0, 1}) {
		t.Errorf("the two opened last stand at %v, want 0 and 1", at)
	}
	open3663(t, first.lead, second.id)
	if _, items = listed3315(t, first.lead, mine3663(nil)); !slices.Equal(at3663(items, second.id, first.id), []int{0, 1}) {
		t.Errorf("opened again, it is not first: %v", at3663(items, second.id, first.id))
	}

	open3663(t, first.peer, first.id)
	_, items = listed3315(t, first.peer, mine3663(nil))
	if at := at3663(items, first.id, second.id); at[0] != 0 || at[1] == 0 {
		t.Errorf("another person's order follows the owner's opens: %v", at)
	}
}

func TestIssue3663_AnAdministratorSeesTheTeamsTheyAreOn(t *testing.T) {
	theirs, other := newWork3259(t, "Theirs 3663"), newWork3259(t, "Other 3663")
	admin := theirs.admin
	own := project2892(t, admin, "Own 3663", "")
	for _, query := range []url.Values{mine3663(url.Values{"q": {"3663"}}), mine3663(url.Values{"q": {"3663"}, "f.role": {"lead"}})} {
		_, items := listed3315(t, admin, query)
		if at := at3663(items, own, theirs.id, other.id); at[0] < 0 || at[1] >= 0 || at[2] >= 0 {
			t.Errorf("an administrator on one team finds %v with %v", at, query)
		}
	}
	all := mine3663(url.Values{"q": {"3663"}})
	delete(all, "f.role")
	if _, items := listed3315(t, admin, all); slices.Contains(at3663(items, own, theirs.id, other.id), -1) {
		t.Error("“All projects you can open” leaves one out")
	}
	if _, items := listed3315(t, theirs.outside, all); at3663(items, theirs.id)[0] >= 0 {
		t.Error("someone on no team is shown a project")
	}
}

func TestIssue3663_AnArchivedProjectIsNotListed(t *testing.T) {
	w := newWork3259(t, "Archived 3663")
	open3663(t, w.lead, w.id)
	w.do(t, "update", map[string]any{"status": "archived"})
	if _, items := listed3315(t, w.lead, mine3663(url.Values{"q": {w.key}})); len(items) != 0 {
		t.Errorf("an archived project is listed: %v", items)
	}
}

func TestIssue3663_TheNumbersAndTheOtherOrders(t *testing.T) {
	late, calm := newWork3259(t, "Late 3663"), newWork3259(t, "Calm 3663")
	late.item(t, map[string]any{"title": "Order the tills", "due": "2026-01-05"})
	late.item(t, map[string]any{"title": "Copy the keys"})
	calm.item(t, map[string]any{"title": "Count the shelves"})
	_, home := listed3315(t, late.lead, mine3663(url.Values{"q": {late.key}}))
	_, page := listed3315(t, late.lead, url.Values{"q": {late.key}})
	if len(home) != 1 || len(page) != 1 || number2588(home[0]["open"]) != 2 || number2588(home[0]["late"]) != 1 || home[0]["open"] != page[0]["open"] || home[0]["late"] != page[0]["late"] {
		t.Fatalf("the numbers of Home %v and of the Projects page %v", home, page)
	}
	for sort, want := range map[string][]string{"-late": {late.id, calm.id}, "-updated": {calm.id, late.id}, "name": {calm.id, late.id}} {
		_, items := listed3315(t, late.lead, mine3663(url.Values{"sort": {sort}, "q": {"3663"}, "per_page": {"200"}}))
		if at := at3663(items, want...); at[0] < 0 || at[1] < 0 || at[0] > at[1] {
			t.Errorf("in the order %s they stand at %v", sort, at)
		}
	}
}
