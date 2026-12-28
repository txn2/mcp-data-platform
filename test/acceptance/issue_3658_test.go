//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

// Issue #3658: the widget Recently opened of Home lists what a person opened
// last, of the kinds they chose. The kinds are chosen before the number is
// taken, so that eight projects are eight projects whatever was opened after
// them. Each row has one or two facts about its kind.
//
// Wire forms: GET /api/v1/portal/recents takes kind absent, once and repeated
// and limit as a number in the query; POST takes a JSON object of strings.

func opens3658(t *testing.T, c *client, kind, id string) {
	t.Helper()
	if status, out := c.rest(http.MethodPost, recents3654, jsonBody(t, map[string]any{"kind": kind, "id": id})); status != http.StatusNoContent {
		t.Fatalf("opening the %s %s: %d %v", kind, id, status, out)
	}
}

func TestIssue3658_OnlyProjectsIsEightProjectsAfterAHundredAssets(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	want := []string{}
	for i := range 8 {
		id := project2892(t, c, fmt.Sprintf("Opened %d %s", i, nonce("")), "")
		opens3658(t, c, "project", id)
		want = append([]string{"project " + id}, want...)
	}
	asset := saveAsset2502(t, c, nonce("acc3658 "), "text/html", "<p>one</p>", nil)
	others := []string{}
	for _, it := range rows(t, c.got("/api/v1/portal/assets/list?per_page=100"), "items") {
		others = append(others, asString(it["id"]))
	}
	for i := len(others); i < 100; i++ {
		others = append(others, saveAsset2502(t, c, nonce("acc3658 "), "text/html", fmt.Sprintf("<p>%d</p>", i), nil))
	}
	for _, id := range append(others, asset) {
		opens3658(t, c, "asset", id)
	}

	if got, _ := list3654(t, c, recents3654+"?kind=project&limit=8"); !slices.Equal(got, want) {
		t.Errorf("the projects: %v; want the eight opened before the assets, the last first: %v", got, want)
	}
	if got, _ := list3654(t, c, recents3654+"?limit=8"); len(got) != 8 || got[0] != "asset "+asset {
		t.Errorf("everything: %v; want the asset opened last first", got)
	}
	if got, _ := list3654(t, c, recents3654+"?kind=project&kind=asset&limit=3"); len(got) != 3 || got[0] != "asset "+asset {
		t.Errorf("two kinds, three of them: %v", got)
	}
	opens3658(t, c, "project", asString(want[7][len("project "):]))
	if got, _ := list3654(t, c, recents3654+"?limit=1"); !slices.Equal(got, []string{want[7]}) {
		t.Errorf("a project opened again is not the first: %v", got)
	}
	for _, query := range []string{"?kind=table", "?kind=", "?kind=project&kind=table"} {
		if status, _ := c.rest(http.MethodGet, recents3654+query, http.NoBody); status != http.StatusBadRequest {
			t.Errorf("%s answers %d; want 400", query, status)
		}
	}
}

func TestIssue3658_ARowSaysWhatItsKindIsKnownBy(t *testing.T) {
	w := newWork3259(t, "Facts "+nonce(""))
	items := kinds3654(t, w)
	w.item(t, map[string]any{"title": "Order the shelves", "due": "2020-01-02"})
	w.item(t, map[string]any{"title": "Test the tills"})
	for _, it := range items {
		opens3658(t, w.lead, it.kind, it.id)
	}
	row := map[string]map[string]any{}
	for _, it := range rows(t, w.lead.got(recents3654+"?limit=20"), "items") {
		if slices.ContainsFunc(items, func(made item3654) bool { return made.kind == it["kind"] && made.id == it["id"] }) {
			row[asString(it["kind"])] = it
		}
	}
	for kind, facts := range map[string]map[string]any{
		"project":     {"open_items": float64(2), "late_items": float64(1), "lead_email": devOwnerEmail},
		"page":        {"changed_by": devOwnerEmail},
		"file":        {"library": "project:" + w.id, "path": "general", "size_bytes": float64(len("the project plan\n"))},
		"prompt":      {"available_to": "owner", "owner_email": devOwnerEmail},
		"automation":  {"owner_email": devOwnerEmail},
		"application": {"owner_email": devOwnerEmail},
		"site":        {"owner_email": devOwnerEmail},
	} {
		if row[kind] == nil {
			t.Errorf("the %s is not listed", kind)
			continue
		}
		for fact, want := range facts {
			if got := row[kind][fact]; got != want {
				t.Errorf("the %s of the %s is %v; want %v", fact, kind, got, want)
			}
		}
		if asString(row[kind]["name"]) == "" || asString(row[kind]["at"]) == "" {
			t.Errorf("the %s has no name or no time: %v", kind, row[kind])
		}
	}
}
