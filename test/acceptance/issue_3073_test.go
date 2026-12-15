//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Issue #3073: the Assets page has a Starred filter that keeps the assets the
// person starred. It works with the search, the scope and every other filter,
// the count is the server's, and each listed row says whether the caller
// starred it. Stars are private: the filter reads only the caller's own, one
// person's stars never change what another sees, and an asset someone starred
// but can no longer open is left out. An agent narrows manage_asset list and
// search the same way.
//
// Wire forms: GET /api/v1/portal/assets, /assets/search and /assets/facets take
// starred=true as a query string (the one form a query parameter admits);
// manage_asset's `starred` is a JSON boolean (the schema's only type), sent
// as true beside `action`, `scope`, `query` and `tags` as their own strings and
// arrays; PUT and DELETE /api/v1/portal/favorites/asset/{id} take the id in the
// path.

// page3073 reads a portal asset listing as c: the ids of its rows in order,
// its total and the ids it names as starred.
func page3073(t *testing.T, c *client, path string) (ids []string, total int, starred []string) {
	t.Helper()
	status, page := c.rest(http.MethodGet, path, nil)
	if status != http.StatusOK {
		t.Fatalf("GET %s: HTTP %d %v", path, status, page)
	}
	rows, _ := page["data"].([]any)
	for _, r := range rows {
		row, _ := r.(map[string]any)
		if inner, ok := row["asset"].(map[string]any); ok {
			row = inner
		}
		ids = append(ids, fmt.Sprint(row["id"]))
	}
	n, _ := page["total"].(float64)
	list, ok := page["starred"].([]any)
	if !ok {
		t.Fatalf("GET %s: starred is not a list: %v", path, page["starred"])
	}
	for _, s := range list {
		starred = append(starred, fmt.Sprint(s))
	}
	return ids, int(n), starred
}

// unstar3073 removes c's star from an asset.
func unstar3073(c *client, id string) {
	c.rest(http.MethodDelete, "/api/v1/portal/favorites/asset/"+id, nil)
}

// sameSet3073 reports whether got holds exactly want, in any order.
func sameSet3073(got, want []string) bool {
	a, b := slices.Clone(got), slices.Clone(want)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// fixture3073 saves three assets as c under one fresh tag and word, stars the
// first two, and returns the ids, the tag and the word.
func fixture3073(t *testing.T, c *client) (ids []string, tag, word string) {
	t.Helper()
	s := stamp2502()
	word = "sq3073" + s[len(s)-7:]
	tag = "acc3073-" + s[len(s)-7:]
	for _, n := range []string{"one", "two", "three"} {
		ids = append(ids, saveAsset2502(t, c, "acc3073 "+n+" "+word, "text/markdown", "# "+word+" "+n+"\n",
			map[string]any{"tags": []any{tag}}))
	}
	for _, id := range ids[:2] {
		if status := star2504(t, c, id); status != http.StatusNoContent {
			t.Fatalf("starring %s: %d", id, status)
		}
		t.Cleanup(func() { unstar3073(c, id) })
	}
	return ids, tag, word
}

// TestIssue3073_StarredKeepsTheStarredAssetsAndUnstarringTakesOneOut: with
// Starred on, the list is the starred assets only, its count is theirs, and
// every row it lists is named as starred; with it off every asset is listed
// and only the starred ones are named; unstarring one takes it out.
func TestIssue3073_StarredKeepsTheStarredAssetsAndUnstarringTakesOneOut(t *testing.T) {
	analyst := connectAs(t, analystKey)
	ids, tag, _ := fixture3073(t, analyst)

	got, total, starred := page3073(t, analyst, "/api/v1/portal/assets?scope=all&starred=true&tag="+tag)
	if !sameSet3073(got, ids[:2]) || total != 2 {
		t.Fatalf("Starred on lists %v (total %d); want the two starred %v", got, total, ids[:2])
	}
	if !sameSet3073(starred, ids[:2]) {
		t.Errorf("Starred on names %v as starred; want %v", starred, ids[:2])
	}

	got, total, starred = page3073(t, analyst, "/api/v1/portal/assets?scope=all&tag="+tag)
	if !sameSet3073(got, ids) || total != 3 {
		t.Fatalf("Starred off lists %v (total %d); want all three %v", got, total, ids)
	}
	if !sameSet3073(starred, ids[:2]) {
		t.Errorf("Starred off names %v as starred; want the two starred %v", starred, ids[:2])
	}

	unstar3073(analyst, ids[1])
	got, total, _ = page3073(t, analyst, "/api/v1/portal/assets?scope=all&starred=true&tag="+tag)
	if !sameSet3073(got, ids[:1]) || total != 1 {
		t.Errorf("after unstarring %s Starred lists %v (total %d); want only %s", ids[1], got, total, ids[0])
	}
}

// TestIssue3073_StarredCombinesWithSearchScopeTypeTagStatusAndVerified: every
// other filter narrows the starred set further, in the listing, the search and
// the facets, and the count matches the rows.
func TestIssue3073_StarredCombinesWithSearchScopeTypeTagStatusAndVerified(t *testing.T) {
	admin := connect(t)
	ids, tag, word := fixture3073(t, admin)
	admin.call("manage_asset", map[string]any{"action": "update", "asset_id": ids[0], "status": "published"})
	admin.call("manage_asset", map[string]any{"action": "verify", "asset_id": ids[1]})

	cases := []struct {
		name, path string
		want       []string
	}{
		{"search", "/api/v1/portal/assets/search?scope=all&starred=true&q=" + word, ids[:2]},
		{"scope mine", "/api/v1/portal/assets?scope=mine&starred=true&tag=" + tag, ids[:2]},
		{"scope shared", "/api/v1/portal/assets?scope=shared&starred=true&tag=" + tag, nil},
		{"content type", "/api/v1/portal/assets?scope=all&starred=true&content_type=text/markdown&tag=" + tag, ids[:2]},
		{"another type", "/api/v1/portal/assets?scope=all&starred=true&content_type=text/csv&tag=" + tag, nil},
		{"status", "/api/v1/portal/assets?scope=all&starred=true&status=published&tag=" + tag, ids[:1]},
		{"verified", "/api/v1/portal/assets?scope=all&starred=true&verified=true&tag=" + tag, ids[1:2]},
	}
	for _, tc := range cases {
		got, total, _ := page3073(t, admin, tc.path)
		if !sameSet3073(got, tc.want) || total != len(tc.want) {
			t.Errorf("%s: Starred lists %v (total %d); want %v", tc.name, got, total, tc.want)
		}
	}

	status, facets := admin.rest(http.MethodGet, "/api/v1/portal/assets/facets?scope=all&starred=true&tag="+tag, nil)
	if status != http.StatusOK {
		t.Fatalf("facets: HTTP %d %v", status, facets)
	}
	if got := facetCount3073(facets, tag); got != 2 {
		t.Errorf("the tag facet counts %d starred assets under %s; want 2", got, tag)
	}
}

// facetCount3073 reads one tag's count from a facets answer.
func facetCount3073(facets map[string]any, tag string) int {
	tags, _ := facets["tags"].([]any)
	for _, f := range tags {
		m, _ := f.(map[string]any)
		if m["value"] == tag {
			n, _ := m["count"].(float64)
			return int(n)
		}
	}
	return 0
}

// TestIssue3073_OnePersonsStarsNeverChangeWhatAnotherSees: the owner stars an
// asset shared with a colleague; the colleague's Starred list does not hold
// it and their listing does not name it as starred, and the colleague's own
// star is theirs alone.
func TestIssue3073_OnePersonsStarsNeverChangeWhatAnotherSees(t *testing.T) {
	analyst, engineer := connectAs(t, analystKey), connectAs(t, engineerKey)
	ids, tag, _ := fixture3073(t, analyst)
	for _, id := range ids {
		share2502(t, analyst, id, engineerEmail, "viewer")
	}

	got, _, _ := page3073(t, engineer, "/api/v1/portal/assets?scope=all&starred=true&tag="+tag)
	if len(got) != 0 {
		t.Fatalf("the colleague's Starred lists the owner's stars: %v", got)
	}
	got, _, starred := page3073(t, engineer, "/api/v1/portal/assets?scope=all&tag="+tag)
	if !sameSet3073(got, ids) {
		t.Fatalf("the colleague does not see the three shared assets: %v", got)
	}
	if len(starred) != 0 {
		t.Errorf("the colleague's listing names the owner's stars as theirs: %v", starred)
	}

	if status := star2504(t, engineer, ids[2]); status != http.StatusNoContent {
		t.Fatalf("the colleague starring a shared asset: %d", status)
	}
	t.Cleanup(func() { unstar3073(engineer, ids[2]) })
	if got, _, _ := page3073(t, engineer, "/api/v1/portal/assets?scope=all&starred=true&tag="+tag); !sameSet3073(got, ids[2:]) {
		t.Errorf("the colleague's Starred lists %v; want only their own star %s", got, ids[2])
	}
	if got, _, _ := page3073(t, analyst, "/api/v1/portal/assets?scope=all&starred=true&tag="+tag); !sameSet3073(got, ids[:2]) {
		t.Errorf("the colleague's star changed the owner's Starred list: %v", got)
	}
}

// TestIssue3073_AStarredAssetTheCallerCanNoLongerOpenIsLeftOut: a colleague
// stars a shared asset, the owner revokes the share, and the colleague's
// Starred list, search and manage_asset list no longer hold or name it.
func TestIssue3073_AStarredAssetTheCallerCanNoLongerOpenIsLeftOut(t *testing.T) {
	analyst, engineer := connectAs(t, analystKey), connectAs(t, engineerKey)
	ids, tag, word := fixture3073(t, analyst)
	share2502(t, analyst, ids[0], engineerEmail, "viewer")
	if status := star2504(t, engineer, ids[0]); status != http.StatusNoContent {
		t.Fatalf("the colleague starring the shared asset: %d", status)
	}
	t.Cleanup(func() { unstar3073(engineer, ids[0]) })
	if got, _, _ := page3073(t, engineer, "/api/v1/portal/assets?scope=all&starred=true&tag="+tag); !sameSet3073(got, ids[:1]) {
		t.Fatalf("before the revoke the colleague's Starred lists %v; want %s", got, ids[0])
	}

	shares := analyst.call("manage_asset", map[string]any{"action": "list_shares", "asset_id": ids[0]})
	list, _ := shares["shares"].([]any)
	for _, s := range list {
		m, _ := s.(map[string]any)
		if sid, _ := m["share_id"].(string); sid != "" {
			analyst.call("manage_asset", map[string]any{"action": "revoke_share", "share_id": sid})
		}
	}

	for _, path := range []string{
		"/api/v1/portal/assets?scope=all&starred=true&tag=" + tag,
		"/api/v1/portal/assets/search?scope=all&starred=true&q=" + word,
	} {
		if got, total, starred := page3073(t, engineer, path); len(got) != 0 || total != 0 || len(starred) != 0 {
			t.Errorf("%s still holds the asset the colleague can no longer open: %v (total %d, starred %v)", path, got, total, starred)
		}
	}
	out := engineer.call("manage_asset", map[string]any{"action": "list", "scope": "all", "starred": true, "tags": []any{tag}})
	if text := fmt.Sprint(out); strings.Contains(text, ids[0]) {
		t.Errorf("manage_asset list starred names the asset the colleague can no longer open: %.300s", text)
	}
}

// TestIssue3073_AnAgentListsAndSearchesTheCallersStarredAssets: manage_asset
// list and search with starred true return only the caller's starred assets,
// and without it every asset.
func TestIssue3073_AnAgentListsAndSearchesTheCallersStarredAssets(t *testing.T) {
	analyst := connectAs(t, analystKey)
	ids, tag, word := fixture3073(t, analyst)

	listIDs := func(out map[string]any) []string {
		rows, _ := out["assets"].([]any)
		var got []string
		for _, r := range rows {
			m, _ := r.(map[string]any)
			if inner, ok := m["asset"].(map[string]any); ok {
				m = inner
			}
			got = append(got, fmt.Sprint(m["id"]))
		}
		return got
	}

	if got := listIDs(analyst.call("manage_asset", map[string]any{
		"action": "list", "scope": "all", "starred": true, "tags": []any{tag},
	})); !sameSet3073(got, ids[:2]) {
		t.Errorf("manage_asset list starred returns %v; want the two starred %v", got, ids[:2])
	}
	if got := listIDs(analyst.call("manage_asset", map[string]any{
		"action": "list", "scope": "all", "tags": []any{tag},
	})); !sameSet3073(got, ids) {
		t.Errorf("manage_asset list without starred returns %v; want all three %v", got, ids)
	}
	if got := listIDs(analyst.call("manage_asset", map[string]any{
		"action": "search", "query": word, "scope": "all", "starred": true,
	})); !sameSet3073(got, ids[:2]) {
		t.Errorf("manage_asset search starred returns %v; want the two starred %v", got, ids[:2])
	}
}
