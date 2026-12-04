//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Issue #2895: a site's Releases tab can be read. The list returns each
// release's change from the release before it, counted when the release is
// written and equal to the comparison GET .../compare makes, for a patch
// release, an upload and a release published whole; a release written before
// the counts existed has them after the migration's backfill. A release's
// page returns every move that put it into an environment or took it out, a
// removed release keeping its figures and that history. The tab and the page
// are what a person reads, so the layout criteria run in Chromium
// (ui/e2e/site-releases) against the dev stack.
//
// Wire forms: GET /api/v1/portal/sites/{site}/releases takes find in the
// query, a string; GET .../releases/{number} takes the number in the path;
// GET .../compare takes from and to in the query; PUT .../file takes a JSON
// object whose path, content and note are strings and base an integer; DELETE
// .../file takes path, base and note in the query; POST .../promote takes a
// JSON object of strings. manage_site takes command, site and note as strings
// and files as a list of objects whose path and content are utf-8 text. No
// parameter touched admits a second form.

// releases2895 is a site's releases by number, as the list returns them.
func releases2895(t *testing.T, s *site2604, query string) map[int]map[string]any {
	t.Helper()
	status, got := s.rest(t, s.key, http.MethodGet, "/releases"+query, nil)
	want2559(t, "listing releases", status, http.StatusOK, got)
	out := map[int]map[string]any{}
	list, _ := got["releases"].([]any)
	for _, raw := range list {
		r, _ := raw.(map[string]any)
		n, _ := r["number"].(float64)
		out[int(n)] = r
	}
	return out
}

// counts2895 is a release's recorded change, or nil when it has none.
func counts2895(r map[string]any) []int {
	c, ok := r["changes"].(map[string]any)
	if !ok {
		return nil
	}
	n := func(k string) int { v, _ := c[k].(float64); return int(v) }
	return []int{n("added"), n("changed"), n("removed")}
}

// compared2895 is what GET .../compare says from one release to another.
func compared2895(t *testing.T, s *site2604, from, to int) []int {
	t.Helper()
	status, got := s.rest(t, s.key, http.MethodGet, fmt.Sprintf("/compare?from=%d&to=%d", from, to), nil)
	want2559(t, "comparing", status, http.StatusOK, got)
	n := func(k string) int { v, _ := got[k].([]any); return len(v) }
	return []int{n("added"), n("changed"), n("removed")}
}

// publish2895 publishes files to dev through manage_site, whole.
func publish2895(t *testing.T, s *site2604, note string, files map[string]string) {
	t.Helper()
	list := make([]map[string]any, 0, len(files))
	for p, c := range files {
		list = append(list, map[string]any{"path": p, "content": c})
	}
	connectAs(t, s.key).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": note, "files": list})
}

// changes2895 is a site of keyOwner2604's whose dev has served four releases:
// 1 published whole, 2 a patch changing one file, 3 published whole again with
// one file added, one changed and one gone, and 4 a patch deleting a file.
func changes2895(t *testing.T, prefix string) *site2604 {
	t.Helper()
	s := newSite2604(t, keyOwner2604, prefix)
	publish2895(t, s, "First release", map[string]string{"index.html": "<h1>Home</h1>", "about.html": "<h1>About</h1>", "old.html": "<h1>Old</h1>"})
	status, got := s.rest(t, s.key, http.MethodPut, "/file", map[string]any{"path": "index.html", "content": "<h1>Home, changed</h1>", "base": 1, "note": "Edit the home page"})
	want2559(t, "saving a file", status, http.StatusOK, got)
	publish2895(t, s, "Published whole", map[string]string{"index.html": "<h1>Home, changed</h1>", "about.html": "<h1>About us</h1>", "new.html": "<h1>New</h1>"})
	status, got = s.rest(t, s.key, http.MethodDelete, "/file?"+url.Values{"path": {"new.html"}, "base": {"3"}, "note": {"Delete new.html"}}.Encode(), nil)
	want2559(t, "deleting a file", status, http.StatusOK, got)
	return s
}

// TestIssue2895_TheListedCountsEqualTheComparison: each release's counts in
// the list equal GET .../compare from the release before it, for a patch, a
// release published whole and a deleting patch; release 1 adds every file.
func TestIssue2895_TheListedCountsEqualTheComparison(t *testing.T) {
	s := changes2895(t, "acc2895c")
	rels := releases2895(t, s, "")
	if len(rels) != 4 {
		t.Fatalf("want 4 releases, got %d", len(rels))
	}
	if got := counts2895(rels[1]); fmt.Sprint(got) != "[3 0 0]" {
		t.Errorf("release 1 = %v, want every file added", got)
	}
	for n := 2; n <= 4; n++ {
		if got, want := counts2895(rels[n]), compared2895(t, s, n-1, n); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("release %d lists %v, the comparison says %v", n, got, want)
		}
	}
	// Release 3 sends index.html as release 2 left it, so only about.html
	// changed: it is compared with release 2, not with release 1.
	if fmt.Sprint(counts2895(rels[3])) != "[1 1 1]" {
		t.Errorf("release 3, published whole, = %v: it is compared with release 2", counts2895(rels[3]))
	}
	// An agent reads the same counts from manage_site releases.
	listed, _ := connectAs(t, s.key).call("manage_site", map[string]any{"command": "releases", "site": s.name})["releases"].([]any)
	for _, raw := range listed {
		r, _ := raw.(map[string]any)
		n, _ := r["number"].(float64)
		if fmt.Sprint(counts2895(r)) != fmt.Sprint(counts2895(rels[int(n)])) {
			t.Errorf("manage_site releases gives release %v %v, the portal %v", n, counts2895(r), counts2895(rels[int(n)]))
		}
	}
	if len(listed) != 4 {
		t.Errorf("manage_site releases listed %d releases", len(listed))
	}
	if find := releases2895(t, s, "?find=NEW.HTML"); len(find) != 2 || find[3] == nil || find[4] == nil {
		t.Errorf("find=NEW.HTML kept %d releases, want 3 and 4, which wrote or removed it", len(find))
	}
}

// TestIssue2895_AReleaseListsWhereItServed: a release published to dev,
// promoted to prod and then replaced in dev lists those three moves, each with
// who made it and when.
func TestIssue2895_AReleaseListsWhereItServed(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc2895m")
	s.publish(t, s.key, "one")
	s.promote(t, "dev", "prod")
	s.publish(t, s.key, "two")
	status, got := s.rest(t, s.key, http.MethodGet, "/releases/1", nil)
	want2559(t, "reading release 1", status, http.StatusOK, got)
	moves, _ := got["deployments"].([]any)
	var seen []string
	for _, raw := range moves {
		d, _ := raw.(map[string]any)
		seen = append(seen, fmt.Sprintf("%v %v %v->%v", d["environment"], d["action"], d["from_release"], d["to_release"]))
		if d["actor"] == "" || d["created_at"] == "" {
			t.Errorf("a move names no person or time: %v", d)
		}
	}
	want := []string{"dev publish 1->2", "prod promote 0->1", "dev publish 0->1"}
	if strings.Join(seen, ", ") != strings.Join(want, ", ") {
		t.Errorf("release 1's moves = %v, want %v", seen, want)
	}
}

// TestIssue2895_ARemovedReleaseKeepsItsFiguresAndHistory: after the daily
// cleanup removes a release, its page still returns its counts and moves, and
// no files.
func TestIssue2895_ARemovedReleaseKeepsItsFiguresAndHistory(t *testing.T) {
	s := changes2895(t, "acc2895r")
	s.setEnv(t, s.key, "dev", map[string]any{"keep_releases": 1})
	sweep2602(t, s, "delete")
	status, got := s.rest(t, s.key, http.MethodGet, "/releases/2", nil)
	want2559(t, "reading removed release 2", status, http.StatusOK, got)
	files, _ := got["files"].([]any)
	moves, _ := got["deployments"].([]any)
	if got["pruned"] != true || len(files) != 0 || len(moves) != 2 || fmt.Sprint(counts2895(got)) != "[0 1 0]" {
		t.Errorf("removed release 2: pruned=%v files=%d moves=%d counts=%v", got["pruned"], len(files), len(moves), counts2895(got))
	}
}

// TestIssue2895_TheBackfillFillsAnOlderRelease: a release written before the
// counts existed (its counts cleared) has the same counts after the
// migration's backfill statement runs.
func TestIssue2895_TheBackfillFillsAnOlderRelease(t *testing.T) {
	s := changes2895(t, "acc2895b")
	before := releases2895(t, s, "")
	db := devDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `UPDATE site_releases SET changes_added = NULL, changes_changed = NULL, changes_removed = NULL, bytes_change = NULL
		WHERE site_id = (SELECT id FROM sites WHERE name = $1)`, s.name); err != nil {
		t.Fatal(err)
	}
	if cleared := releases2895(t, s, ""); counts2895(cleared[3]) != nil {
		t.Fatalf("the counts were not cleared: %v", cleared[3])
	}
	raw, err := os.ReadFile("../../pkg/database/migrate/migrations/000285_site_release_changes.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	const marker = "-- The releases written before this."
	i := strings.Index(string(raw), marker)
	if i < 0 {
		t.Fatal("the migration names no backfill")
	}
	if _, err := db.ExecContext(ctx, string(raw)[i+len(marker):]); err != nil {
		t.Fatal(err)
	}
	after := releases2895(t, s, "")
	for n := 1; n <= 4; n++ {
		if fmt.Sprint(counts2895(after[n])) != fmt.Sprint(counts2895(before[n])) {
			t.Errorf("release %d after the backfill = %v, before = %v", n, counts2895(after[n]), counts2895(before[n]))
		}
	}
}

// browser2895 builds a site of seven releases (notes up to 2,000 characters,
// one published whole, the oldest removed) and runs the Releases tab's browser
// cases whose names match grep.
func browser2895(t *testing.T, grep string) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc2895p")
	long := strings.Repeat("The header stays at the top while the list scrolls, and the columns line up with the headings. ", 25)[:2000]
	for i := 1; i <= 7; i++ {
		note := "Release " + strconv.Itoa(i) + ": " + long[:min(len(long), 300*i)]
		if len(note) > 2000 {
			note = note[:2000]
		}
		files := map[string]string{"index.html": fmt.Sprintf("<h1>v%d</h1>", i), "about.html": "<h1>About</h1>"}
		if i == 5 {
			files["phone.css"] = "body{}"
		}
		publish2895(t, s, note, files)
	}
	s.setEnv(t, s.key, "dev", map[string]any{"keep_releases": 5})
	sweep2602(t, s, "delete")
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/site-releases/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "SITES_BASE_URL="+baseURL(), "SITES_API_KEY="+keyOwner2604, "SITES_SITE="+s.name)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// TestIssue2895_TheListFitsAndEachRowOpens: at 1280px every column is inside
// the card with no sideways scroll, each note shows at most two lines, each
// row names when and by whom; a click anywhere on a row, or Enter on it,
// opens the release.
func TestIssue2895_TheListFitsAndEachRowOpens(t *testing.T) {
	browser2895(t, "fits at desktop width|opens from a click|opens from Enter")
}

// TestIssue2895_ARemovedReleasesPageOffersNothingToDo: a removed release's
// page shows its figures and history and no file list, diff, Open or Promote.
func TestIssue2895_ARemovedReleasesPageOffersNothingToDo(t *testing.T) {
	browser2895(t, "removed release")
}

// TestIssue2895_NothingOverflowsAtPhoneWidth: at 390px the Releases tab has no
// sideways scroll, and every row's number, note and published time is visible.
func TestIssue2895_NothingOverflowsAtPhoneWidth(t *testing.T) {
	browser2895(t, "phone width")
}
