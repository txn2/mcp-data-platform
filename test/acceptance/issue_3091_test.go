//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3091: manage_site releases answers a page of a site's
// releases, newest first, with the total and the environments serving each,
// and the portal's release list pages the same way.
//
// Wire forms: manage_site takes command and site as strings, limit and offset
// as integers, and files as a list of objects whose path and content are
// strings; the criteria send limit and offset as JSON numbers, which is the
// only form an integer parameter admits. The portal route is sent limit and
// offset in the query string, and promote a JSON object whose from, to and
// reason are strings.

const releases3091 = 300

// site3091 is a site with 300 releases published by its owner, the newest
// served by dev; the criteria promote it to prod as they need.
func site3091(t *testing.T) (*site2604, *client) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "rel3091-")
	var owner *client
	for n := 1; n <= releases3091; n++ {
		// A client has two minutes for all it does; the publishes are only the
		// setting, so each fifty have a client of their own.
		if n%50 == 1 {
			owner = connectAs(t, keyOwner2604)
		}
		owner.call("manage_site", map[string]any{
			"command": "publish", "site": s.name, "note": fmt.Sprintf("v%d", n),
			"files": []map[string]any{{"path": "index.html", "content": fmt.Sprintf("<h1>v%d</h1>", n)}},
		})
	}
	return s, connectAs(t, keyOwner2604)
}

// numbers3091 is each listed release's number, in the order answered.
func numbers3091(t *testing.T, out map[string]any) []int {
	t.Helper()
	list, ok := out["releases"].([]any)
	if !ok {
		t.Fatalf("releases is not a list: %v", firstRunes(fmt.Sprint(out), 400))
	}
	got := make([]int, 0, len(list))
	for _, r := range list {
		n, _ := asMap(r)["number"].(float64)
		got = append(got, int(n))
	}
	return got
}

// servedBy3091 is the served_by of release n on the page.
func servedBy3091(t *testing.T, out map[string]any, n int) []string {
	t.Helper()
	for _, r := range out["releases"].([]any) {
		m := asMap(r)
		if num, _ := m["number"].(float64); int(num) != n {
			continue
		}
		list, ok := m["served_by"].([]any)
		if !ok {
			t.Fatalf("release %d carries no served_by list: %v", n, m["served_by"])
		}
		got := make([]string, 0, len(list))
		for _, e := range list {
			got = append(got, fmt.Sprint(e))
		}
		return got
	}
	t.Fatalf("release %d is not on the page", n)
	return nil
}

// TestIssue3091_ReleasesArePagedNewestFirst: with 300 releases, releases with
// no limit answers 20, newest first, and total 300; offset 20 limit 5 answers
// 280 down to 276; out of range is refused naming the range; the portal's
// first page is 20 of 300 with no page asked for.
func TestIssue3091_ReleasesArePagedNewestFirst(t *testing.T) {
	s, owner := site3091(t)

	first := owner.call("manage_site", map[string]any{"command": "releases", "site": s.name})
	got := numbers3091(t, first)
	if len(got) != 20 || got[0] != releases3091 || got[19] != releases3091-19 {
		t.Fatalf("the first page is %v, not the 20 newest", got)
	}
	if total, _ := first["total"].(float64); int(total) != releases3091 {
		t.Fatalf("total is %v, not %d", first["total"], releases3091)
	}

	page := owner.call("manage_site", map[string]any{"command": "releases", "site": s.name, "offset": 20, "limit": 5})
	if got := fmt.Sprint(numbers3091(t, page)); got != "[280 279 278 277 276]" {
		t.Fatalf("offset 20 limit 5 answered %s", got)
	}

	for _, args := range []map[string]any{{"limit": 201}, {"limit": -1}, {"offset": -1}} {
		args["command"], args["site"] = "releases", s.name
		res, text, err := owner.callRaw("manage_site", args)
		if err != nil {
			t.Fatalf("releases %v: %v", args, err)
		}
		if !res.IsError || !strings.Contains(text, "limit is 0 to 200") {
			t.Errorf("releases %v was not refused naming the range: %s", args, firstRunes(text, 300))
		}
	}

	status, list := s.rest(t, keyOwner2604, http.MethodGet, "/releases", nil)
	want2559(t, "the portal's release list", status, http.StatusOK, list)
	if n := len(numbers3091(t, list)); n != 20 || list["total"] != float64(releases3091) || list["limit"] != float64(20) {
		t.Fatalf("the portal's first page holds %d releases, total %v, limit %v", n, list["total"], list["limit"])
	}
	status, next := s.rest(t, keyOwner2604, http.MethodGet, "/releases?offset=20&limit=20", nil)
	want2559(t, "the portal's second page", status, http.StatusOK, next)
	if got := numbers3091(t, next); len(got) != 20 || got[0] != releases3091-20 {
		t.Fatalf("the portal's second page is %v", got)
	}
	status, bad := s.rest(t, keyOwner2604, http.MethodGet, "/releases?limit=201", nil)
	want2559(t, "a portal page over the maximum", status, http.StatusBadRequest, bad)
}

// TestIssue3091_EachReleaseNamesWhereItIsServed: the release prod serves
// carries served_by naming prod, and after a promote the next releases call
// moves prod to the promoted release.
func TestIssue3091_EachReleaseNamesWhereItIsServed(t *testing.T) {
	s, owner := site3091(t)
	s.promote(t, "dev", "prod")
	owner.call("manage_site", map[string]any{
		"command": "publish", "site": s.name, "note": "next",
		"files": []map[string]any{{"path": "index.html", "content": "<h1>next</h1>"}},
	})

	before := owner.call("manage_site", map[string]any{"command": "releases", "site": s.name, "limit": 5})
	if got := servedBy3091(t, before, releases3091); !contains3091(got, "prod") || contains3091(got, "dev") {
		t.Fatalf("release %d is served by %v, want prod alone", releases3091, got)
	}
	if got := servedBy3091(t, before, releases3091+1); fmt.Sprint(got) != "[dev]" {
		t.Fatalf("the newest release is served by %v, want [dev]", got)
	}
	if got := servedBy3091(t, before, releases3091-1); len(got) != 0 {
		t.Fatalf("a release nobody serves carries served_by %v", got)
	}

	s.promote(t, "dev", "prod")
	after := owner.call("manage_site", map[string]any{"command": "releases", "site": s.name, "limit": 5})
	if got := servedBy3091(t, after, releases3091+1); !contains3091(got, "prod") {
		t.Fatalf("after the promote the newest release is served by %v, without prod", got)
	}
	if got := servedBy3091(t, after, releases3091); contains3091(got, "prod") {
		t.Fatalf("after the promote release %d is still served by %v", releases3091, got)
	}
}

func contains3091(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
