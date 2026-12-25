//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Issue #3571: a change to a layout can alter every page of a site, and is
// often meant to alter none. manage_site compare says which it did, for what two
// releases serve.
//
// Acceptance:
//
//   - with a release that only re-indents a layout, every page is whitespace
//     only and none is different;
//   - with a release that changes one word in an include, each page that uses it
//     is different, and its excerpt shows the old and new line with its number;
//   - an added page, a removed page and a changed image are each reported so,
//     and a changed space inside <pre> is a difference;
//   - path_pattern and change limit the list and not the counts, and following
//     the paging reads every changed path once;
//   - manage_asset diff with rendered true returns one page's diff;
//   - a release removed by the release limit is refused, naming it;
//   - a branch's release is compared before anything is released;
//   - a site of 2,000 pages is compared within one call;
//   - the portal's routes answer the counts, the groups and a page's diff.
//
// Never: page text to someone who cannot read both sides (a viewer of one
// environment reads what it serves and no other release, by number or by name,
// through the tool or the routes); a page made from an environment's records to
// someone who cannot open that environment, or where one side is a release; a
// record hidden until later, or any count of it.
//
// How the view is drawn, in both themes and at phone width, is what a person
// looks at: ui/src/pages/sites/releases/releases.test.tsx holds its groups, its
// counts and its dialog.
//
// Wire forms: manage_site compare takes site, from, to, path_pattern and change
// as strings and limit and offset as integers; from and to hold a release number
// as a string ("2"), an environment ("dev"), or a branch's ("<branch>/dev"), and
// each is sent. manage_asset diff takes asset_id as a string, rendered as a
// boolean and from_version and to_version as integers. The routes take the same
// in the query, change repeated.

// source3571 is the site's layout, include and pages.
func source3571(indent, word string) map[string]string {
	return map[string]string{
		"_layouts/default.html": "<!doctype html>\n<html>\n<body>\n" + indent + "<main>\n" + indent + "{{ content }}\n" + indent + "</main>\n{% include \"footer.html\" %}\n</body>\n</html>\n",
		"_includes/footer.html": "<footer>Open " + word + "</footer>\n",
		"index.html":            "---\nlayout: default\n---\n<h1>Home</h1>\n",
		"about/index.html":      "---\nlayout: default\n---\n<h1>About</h1>\n",
		"code/index.html":       "---\nlayout: default\n---\n<pre>a  b</pre>\n",
		"plain.html":            "<p>No layout</p>\n",
		"logo.svg":              "<svg xmlns=\"http://www.w3.org/2000/svg\"/>",
		"photo.png":             "\x01\x02 one",
	}
}

// publish3571 publishes files over base, 0 for a whole release, and answers the
// release's number.
func publish3571(t *testing.T, s *site2604, base int, files map[string]string, deleted ...string) int {
	t.Helper()
	list := make([]map[string]any, 0, len(files)+len(deleted))
	for p, body := range files {
		list = append(list, map[string]any{"path": p, "content": body})
	}
	for _, p := range deleted {
		list = append(list, map[string]any{"path": p, "delete": true})
	}
	args := map[string]any{"command": "publish", "site": s.name, "note": "acceptance 3571", "files": list}
	if base > 0 {
		args["base"] = base
	}
	connectAs(t, s.key).call("manage_site", args)
	return s.release2617(t, "dev")
}

func compare3571(t *testing.T, s *site2604, args map[string]any) map[string]any {
	t.Helper()
	full := map[string]any{"command": "compare", "site": s.name}
	for k, v := range args {
		full[k] = v
	}
	return connectAs(t, s.key).call("manage_site", full)
}

// counts3571 is a comparison's counts: different, added, removed, whitespace and
// identical.
func counts3571(got map[string]any) string {
	c := asMap(got["counts"])
	return fmt.Sprint(asInt(c["different"]), asInt(c["added"]), asInt(c["removed"]), asInt(c["whitespace"]), asInt(c["identical"]))
}

// pages3571 is each path a comparison lists, with its group.
func pages3571(got map[string]any) []string {
	out := []string{}
	for _, p := range asList(got["pages"]) {
		out = append(out, asString(p["change"])+" "+asString(p["path"]))
	}
	return out
}

// page3571 is one listed path.
func page3571(t *testing.T, got map[string]any, path string) map[string]any {
	t.Helper()
	for _, p := range asList(got["pages"]) {
		if p["path"] == path {
			return p
		}
	}
	t.Fatalf("%s is not listed: %v", path, pages3571(got))
	return nil
}

// layoutSite3571 is a site whose dev has served three releases: 1 whole, 2 that
// only indents the layout, and 3 that changes one word of the include.
func layoutSite3571(t *testing.T) *site2604 {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3571-")
	publish3571(t, s, 0, source3571("", "daily"))
	publish3571(t, s, 1, map[string]string{"_layouts/default.html": source3571("    ", "")["_layouts/default.html"]})
	if n := publish3571(t, s, 2, map[string]string{"_includes/footer.html": "<footer>Open weekly</footer>\n"}); n != 3 {
		t.Fatalf("dev serves release %d, want 3", n)
	}
	return s
}

func TestIssue3571_AnIndentedLayoutIsWhitespaceAlone(t *testing.T) {
	s := layoutSite3571(t)
	got := compare3571(t, s, map[string]any{"from": "1", "to": "2"})
	if counts3571(got) != "0 0 0 3 3" {
		t.Errorf("indenting the layout counts %v", got["counts"])
	}
	want := []string{"whitespace about/index.html", "whitespace code/index.html", "whitespace index.html"}
	if !slices.Equal(pages3571(got), want) {
		t.Errorf("it lists %v, want %v", pages3571(got), want)
	}
}

func TestIssue3571_AWordOfAnIncludeIsShownOnEachPage(t *testing.T) {
	s := layoutSite3571(t)
	// Neither side named: dev, and the release it was made from.
	for what, args := range map[string]map[string]any{"named": {"from": "2", "to": "3"}, "left out": {}} {
		got := compare3571(t, s, args)
		if counts3571(got) != "3 0 0 0 3" {
			t.Errorf("%s: changing a word counts %v", what, got["counts"])
		}
		for _, path := range []string{"index.html", "about/index.html", "code/index.html"} {
			x := asMap(page3571(t, got, path)["excerpt"])
			from, to := asList(x["from"]), asList(x["to"])
			if len(from) != 1 || len(to) != 1 || from[0]["text"] != "<footer>Open daily</footer>" || to[0]["text"] != "<footer>Open weekly</footer>" || asInt(from[0]["line"]) < 2 || asInt(from[0]["line"]) != asInt(to[0]["line"]) {
				t.Errorf("%s: %s shows %v", what, path, x)
			}
		}
	}
}

func TestIssue3571_EachKindOfChangeIsReported(t *testing.T) {
	s := layoutSite3571(t)
	publish3571(t, s, 3, map[string]string{
		"new.html": "<p>New</p>", "photo.png": "\x01\x02 two", "_redirects": "/old /new.html 301\n",
		"code/index.html": "---\nlayout: default\n---\n<pre>a b</pre>\n",
	}, "plain.html")
	got := compare3571(t, s, map[string]any{"from": "3", "to": "dev"})
	want := []string{"different code/index.html", "different photo.png", "added new.html", "removed plain.html"}
	if !slices.Equal(pages3571(got), want) || counts3571(got) != "2 1 1 0 3" {
		t.Errorf("it lists %v with %v, want %v", pages3571(got), got["counts"], want)
	}
	photo := page3571(t, got, "photo.png")
	if !strings.Contains(asString(photo["note"]), "Not a text file") || photo["excerpt"] != nil {
		t.Errorf("an image is shown as %v", photo)
	}
	added, _ := got["redirects_added"].([]any)
	removed, isList := got["redirects_removed"].([]any)
	if len(added) != 1 || !isList || len(removed) != 0 {
		t.Errorf("redirects added %v, removed %v", got["redirects_added"], got["redirects_removed"])
	}
}

func TestIssue3571_TheListIsNarrowedAndReadOnce(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3571p-")
	was, is := map[string]string{}, map[string]string{}
	for i := range 23 {
		name := fmt.Sprintf("guides/%02d.html", i)
		was[name], is[name] = "<p>one</p>", "<p>two</p>"
	}
	was["index.html"], is["index.html"] = "<p>one</p>", "<p>one</p>\n"
	is["added.html"] = "<p>added</p>"
	publish3571(t, s, 0, was)
	publish3571(t, s, 1, is)

	seen := []string{}
	for offset, calls := 0, 0; ; calls++ {
		if calls > 5 {
			t.Fatal("the paging does not end")
		}
		got := compare3571(t, s, map[string]any{"limit": 10, "offset": offset})
		if counts3571(got) != "23 1 0 1 0" || asInt(got["total"]) != 25 {
			t.Fatalf("at offset %d the counts are %v of %v", offset, got["counts"], got["total"])
		}
		seen = append(seen, pages3571(got)...)
		if offset = asInt(got["next_offset"]); offset == 0 {
			break
		}
	}
	if len(seen) != 25 || len(slices.Compact(slices.Sorted(slices.Values(seen)))) != 25 {
		t.Errorf("following the paging read %d paths: %v", len(seen), seen)
	}
	for _, tc := range []struct {
		args map[string]any
		want []string
	}{
		{map[string]any{"path_pattern": "guides/0[12].html"}, []string{"different guides/01.html", "different guides/02.html"}},
		{map[string]any{"change": "added"}, []string{"added added.html"}},
		{map[string]any{"change": "whitespace"}, []string{"whitespace index.html"}},
		{map[string]any{"change": "removed"}, []string{}},
		{map[string]any{"change": "different", "path_pattern": "index.*"}, []string{}},
	} {
		got := compare3571(t, s, tc.args)
		if !slices.Equal(pages3571(got), tc.want) || counts3571(got) != "23 1 0 1 0" {
			t.Errorf("%v lists %v with %v, want %v and the whole site's counts", tc.args, pages3571(got), got["counts"], tc.want)
		}
		if list, ok := got["pages"].([]any); !ok || len(list) != len(tc.want) {
			t.Errorf("%v: pages is %v, never null", tc.args, got["pages"])
		}
	}
	for want, args := range map[string]map[string]any{
		"limit is 1 to 200": {"limit": 201}, "is not a release number or an environment": {"from": "no such!"},
		"it takes one of: different, added, removed, whitespace": {"change": "moved"}, "release 9": {"to": "9"},
	} {
		args["command"], args["site"] = "compare", s.name
		refused2893(t, s.key, args, want)
	}
}

func TestIssue3571_OnePagesDiff(t *testing.T) {
	s := layoutSite3571(t)
	c := connectAs(t, s.key)
	ref := "mcp:site:" + s.name + "/dev/about/index.html"
	for what, args := range map[string]map[string]any{"named": {"from_version": 2, "to_version": 3}, "left out": {}} {
		args["action"], args["asset_id"], args["rendered"] = "diff", ref, true
		got := c.call("manage_asset", args)
		diff := asString(got["diff"])
		if got["change"] != "different" || asInt(got["from_version"]) != 2 || asInt(got["to_version"]) != 3 ||
			!strings.Contains(diff, "-<footer>Open daily</footer>\n+<footer>Open weekly</footer>") || strings.Contains(diff, "{%") {
			t.Errorf("%s: the page's diff is %v", what, got)
		}
	}
	if got := c.call("manage_asset", map[string]any{"action": "diff", "asset_id": ref, "rendered": true, "from_version": 1, "to_version": 2}); got["change"] != "whitespace" || !strings.Contains(asString(got["diff"]), "+    <main>") {
		t.Errorf("an indented page's diff is %v", got)
	}
	// Without rendered it is the source's, as before.
	src := c.call("manage_asset", map[string]any{"action": "diff", "asset_id": "mcp:site:" + s.name + "/dev/_includes/footer.html", "from_version": 2, "to_version": 3})
	if !strings.Contains(asString(src["diff"]), "+<footer>Open weekly</footer>") {
		t.Errorf("the source's diff is %v", src)
	}
	res, text, err := c.callRaw("manage_asset", map[string]any{"action": "diff", "asset_id": "mcp:site:" + s.name + "/dev", "rendered": true})
	if err != nil || !res.IsError || !strings.Contains(text, "manage_site compare") {
		t.Errorf("a rendered diff of a whole site answers %v %s", err, text)
	}
}

func TestIssue3571_ARemovedReleaseIsRefusedByName(t *testing.T) {
	s := layoutSite3571(t)
	keep2602(t, keyOwner2604, s, "dev", 1)
	if got := prunedIn2602(t, sweep2602(t, s, "delete"), s); !slices.Contains(got, 1) {
		t.Fatalf("the sweep removed %v, want release 1", got)
	}
	want := "release 1 was removed by the release limit, so it cannot be compared"
	refused2893(t, s.key, map[string]any{"command": "compare", "site": s.name, "from": "1"}, want)
	refused2893(t, s.key, map[string]any{"command": "compare", "site": s.name, "from": "3", "to": "1"}, want)
	status, got := s.rest(t, s.key, http.MethodGet, "/compare-pages?from=1&to=3", nil)
	if status != http.StatusUnprocessableEntity || !strings.Contains(asString(got["_raw"]), want) {
		t.Errorf("the portal answers %d %v", status, got["_raw"])
	}
	res, text, err := connectAs(t, s.key).callRaw("manage_asset", map[string]any{"action": "diff", "asset_id": "mcp:site:" + s.name + "/dev/index.html", "rendered": true, "from_version": 1})
	if err != nil || !res.IsError || !strings.Contains(text, want) {
		t.Errorf("a page's diff answers %v %s", err, text)
	}
}

func TestIssue3571_ABranchIsComparedBeforeItIsReleased(t *testing.T) {
	s, _ := original2893(t)
	b, _ := start2893(t, s, s.key, "prod")
	publish3571(t, b, 1, map[string]string{"about.html": "<h1>About</h1><p>the branch's about</p>"})
	for _, to := range []string{b.name + "/dev", b.name + "/2"} {
		got := compare3571(t, s, map[string]any{"from": "prod", "to": to})
		if fmt.Sprint(pages3571(got)) != "[different about.html]" || asMap(got["to"])["site"] != b.name || asInt(asMap(got["to"])["release"]) != 2 {
			t.Errorf("prod against %s lists %v, to %v", to, pages3571(got), got["to"])
		}
	}
	if n := s.release2617(t, "dev"); n != 1 {
		t.Errorf("comparing moved the original's dev to %d", n)
	}
}

func TestIssue3571_TwoThousandPages(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3571k-")
	c := connectAs(t, s.key)
	entries := []issue1879Entry{
		{name: "_layouts/default.html", body: source3571("", "")["_layouts/default.html"]},
		{name: "_includes/footer.html", body: "<footer>Open daily</footer>\n"},
	}
	for i := range 2000 {
		entries = append(entries, issue1879Entry{name: fmt.Sprintf("p/%04d.html", i), body: fmt.Sprintf("---\nlayout: default\n---\n<h1>Page %d</h1>\n%s", i, strings.Repeat("<p>A paragraph of the page.</p>\n", 40))})
	}
	archive := issue1879Store(t, c, "big-"+unique1579()+".zip", issue1879Zip(t, entries...))
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "archive": archive})
	// A publish of an archive may go on in the background.
	pollUntil3571(t, "the first release", func() bool { return s.release2617(t, "dev") == 1 })
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "files": []map[string]any{{"path": "_includes/footer.html", "content": "<footer>Open weekly</footer>\n"}}})
	pollUntil3571(t, "the second release", func() bool { return s.release2617(t, "dev") == 2 })

	started := time.Now()
	got := compare3571(t, s, map[string]any{"from": "1", "to": "2", "limit": 200, "offset": 1800})
	t.Logf("2,000 pages were compared in %s", time.Since(started).Round(time.Millisecond))
	if counts3571(got) != "2000 0 0 0 0" || len(asList(got["pages"])) != 200 || got["next_offset"] != nil {
		t.Errorf("2,000 pages count %v, the last part has %d and next_offset %v", got["counts"], len(asList(got["pages"])), got["next_offset"])
	}
}

// pollUntil3571 waits for done, to a bound.
func pollUntil3571(t *testing.T, what string, done func() bool) {
	t.Helper()
	pollUntil2518(t, func() (pageResponse, bool) { return pageResponse{}, done() })
	if !done() {
		t.Fatalf("%s did not come", what)
	}
}

func TestIssue3571_ThePortalsRoutes(t *testing.T) {
	s := layoutSite3571(t)
	publish3571(t, s, 3, map[string]string{"new.html": "<p>New</p>"}, "plain.html")
	status, got := s.rest(t, s.key, http.MethodGet, "/compare-pages?from=1&to=4", nil)
	want2559(t, "comparing pages", status, http.StatusOK, got)
	if counts3571(got) != "3 1 1 0 2" {
		t.Errorf("the counts are %v", got["counts"])
	}
	status, got = s.rest(t, s.key, http.MethodGet, "/compare-pages?from=1&to=4&change=added&change=removed&limit=1", nil)
	want2559(t, "one group", status, http.StatusOK, got)
	if fmt.Sprint(pages3571(got)) != "[added new.html]" || asInt(got["total"]) != 2 || asInt(got["next_offset"]) != 1 {
		t.Errorf("added and removed list %v, %v in all, next %v", pages3571(got), got["total"], got["next_offset"])
	}
	status, got = s.rest(t, s.key, http.MethodGet, "/compare-pages/diff?"+url.Values{"from": {"2"}, "to": {"dev"}, "path": {"about/index.html"}}.Encode(), nil)
	want2559(t, "a page's diff", status, http.StatusOK, got)
	if !strings.Contains(asString(got["diff"]), "+<footer>Open weekly</footer>") || got["change"] != "different" || got["truncated"] != false {
		t.Errorf("the page's diff is %v", got)
	}
	// The path-only comparison answers as it did.
	status, got = s.rest(t, s.key, http.MethodGet, "/compare?from=3&to=4", nil)
	want2559(t, "comparing by path", status, http.StatusOK, got)
	if fmt.Sprint(got["added"], got["removed"]) != "[new.html] [plain.html]" || strings.Contains(asString(got["_raw"]), "<p>") {
		t.Errorf("the path-only comparison is %v", got)
	}
}

// TestIssue3571_PageTextIsForWhoCanReadBothSides: someone who was shared stage
// reads what stage serves, and no other release or environment.
func TestIssue3571_PageTextIsForWhoCanReadBothSides(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3571a-")
	const secret = "the word nobody else has seen"
	s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, s.name, "stage")
	publish3571(t, s, 0, map[string]string{"index.html": "<p>" + secret + "</p>"})
	publish3571(t, s, 1, map[string]string{"index.html": "<p>open to stage</p>"})
	s.promote(t, "dev", "stage")
	publish3571(t, s, 2, map[string]string{"index.html": "<p>" + secret + ", again</p>"})

	peer := connectAs(t, keyPeer2604)
	ask := func(from, to string) []string {
		args := map[string]any{"command": "compare", "site": s.name, "from": from, "to": to}
		page := map[string]any{"action": "diff", "asset_id": "mcp:site:" + s.name + "/stage/index.html", "rendered": true}
		_, list, err := peer.callRaw("manage_site", args)
		if err != nil {
			t.Fatal(err)
		}
		_, diff, err := peer.callRaw("manage_asset", page)
		if err != nil {
			t.Fatal(err)
		}
		q := url.Values{"from": {from}, "to": {to}, "path": {"index.html"}}.Encode()
		_, viaList := s.rest(t, keyPeer2604, http.MethodGet, "/compare-pages?"+q, nil)
		_, viaPage := s.rest(t, keyPeer2604, http.MethodGet, "/compare-pages/diff?"+q, nil)
		return []string{list, diff, asString(viaList["_raw"]), asString(viaPage["_raw"])}
	}
	never := func(who string) {
		t.Helper()
		for _, pair := range [][2]string{{"1", "2"}, {"2", "3"}, {"stage", "dev"}, {"dev", "stage"}, {"1", "stage"}, {"stage", "3"}, {"", "stage"}} {
			for i, text := range ask(pair[0], pair[1]) {
				if strings.Contains(text, "nobody else") {
					t.Errorf("%s read page text comparing %v (answer %d): %s", who, pair, i, text)
				}
			}
		}
	}
	never("someone with no access")
	refused2893(t, keyPeer2604, map[string]any{"command": "compare", "site": s.name, "from": "stage", "to": "stage"}, "")

	s.share(t, keyOwner2604, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"stage"}})
	never("a viewer of stage")
	// What stage serves is theirs to read, by its name and by its number.
	for _, from := range []string{"stage", "2"} {
		got := peer.call("manage_site", map[string]any{"command": "compare", "site": s.name, "from": from, "to": "stage"})
		if counts3571(got) != "0 0 0 0 1" {
			t.Errorf("a viewer comparing stage with %s reads %v", from, got["counts"])
		}
	}
	status, _ := s.rest(t, keyPeer2604, http.MethodGet, "/compare-pages?from=2&to=3", nil)
	if status != http.StatusForbidden {
		t.Errorf("a release a viewer cannot read answers %d, want 403", status)
	}
}

// TestIssue3571_RecordsPagesFollowTheirEnvironment: pages made from records are
// compared between two environments, left out where one side is a release, and a
// record hidden until later is in neither the list nor a count.
func TestIssue3571_RecordsPagesFollowTheirEnvironment(t *testing.T) {
	s, _, ids := contentSite2955(t, map[string]string{"draft.json": `{"title":"Draft"}`, "later.json": `{"title":"Later"}`})
	c := connectAs(t, keyOwner2604)
	live := newLibrary2591(t, keyOwner2604)
	live.post(t, "live.json", `{"title":"Live"}`)
	c.call("manage_site", media3162(s, "stage", live.override3162(true)))
	shows2955(t, s, "/posts/live/", "<title>Live</title>")
	status, hid := rest2559(t, keyOwner2604, http.MethodPatch, "/api/v1/resources/"+ids["later.json"], map[string]any{"visible_from": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)})
	want2559(t, "hiding a record", status, http.StatusOK, hid)

	args := map[string]any{"command": "compare", "site": s.name, "from": "stage", "to": "dev"}
	var got map[string]any
	pollUntil3571(t, "dev without its hidden record", func() bool {
		got = c.call("manage_site", args)
		return slices.Contains(pages3571(got), "added posts/draft/index.html") && !strings.Contains(fmt.Sprint(got), "later")
	})
	if !slices.Contains(pages3571(got), "removed posts/live/index.html") || asInt(asMap(got["counts"])["added"]) != 1 || got["left_out"] != nil {
		t.Errorf("stage against dev: %v, %v, left out %v", pages3571(got), got["counts"], got["left_out"])
	}
	for _, args := range []map[string]any{{"from": "1", "to": "dev"}, {"from": "1", "to": "1"}} {
		got := compare3571(t, s, args)
		if len(pages3571(got)) != 0 || !strings.Contains(asString(got["left_out"]), "content records are not compared") {
			t.Errorf("%v with a release: %v, left out %v", args, pages3571(got), got["left_out"])
		}
	}
	// Someone shared stage does not read dev's records.
	s.share(t, keyOwner2604, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"stage"}})
	res, text, err := connectAs(t, keyPeer2604).callRaw("manage_site", args)
	if err != nil || !res.IsError || strings.Contains(text, "raft") {
		t.Errorf("a viewer of stage comparing it with dev reads %v %s", err, text)
	}
}
