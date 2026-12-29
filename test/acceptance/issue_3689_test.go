//go:build integration

package acceptance

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3689: a site-wide locate searches the files path_pattern
// names, counts those alone, names every matching file with its count on the
// first page, and pages through each match once; the files it names are the
// files a patch with the same pattern would change. The portal's own search of
// a site takes no pattern and is as it was.
//
// Wire forms: manage_site locate takes site, path, find and path_pattern as
// strings and limit, offset and release as integers; patch takes path_pattern as
// a string, edits as a list of {find, replace, occurrence} and dry_run as a boolean.

const phrase3689 = "harbor-3689"

// site3689 is a site with the phrase in Markdown, CSS and an include: each of
// 30 pages under docs holds it four times.
func site3689(t *testing.T, c *client) (*siteClient, map[string]int) {
	t.Helper()
	s := newSite2518(t, c)
	line := phrase3689 + " here\n"
	files := []map[string]any{
		{"path": "index.html", "content": "<p>" + phrase3689 + "</p>\n"},
		{"path": "css/site.css", "content": "/* " + phrase3689 + " */\n"},
		{"path": "docs/theme.css", "content": "/* " + phrase3689 + " */\n"},
		{"path": "_includes/nav.html", "content": "<nav>" + phrase3689 + "</nav>\n"},
		{"path": "docs/none.md", "content": "Nothing to find.\n"},
	}
	want := map[string]int{}
	for i := range 30 {
		p := fmt.Sprintf("docs/part%d/page-%02d.md", i%3, i)
		files = append(files, map[string]any{"path": p, "content": strings.Repeat(line, 4)})
		want[p] = 4
	}
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "files": files})
	return s, want
}

func locate3689(c *client, s *siteClient, more map[string]any) map[string]any {
	args := map[string]any{"command": "locate", "site": s.name, "find": phrase3689}
	for k, v := range more {
		args[k] = v
	}
	return c.call("manage_site", args)
}

// TestIssue3689_ThePatternNarrowsAndPagesReachEveryMatch.
func TestIssue3689_ThePatternNarrowsAndPagesReachEveryMatch(t *testing.T) {
	c := connect(t)
	s, want := site3689(t, c)
	const pattern = "docs/**/*.md"
	first := locate3689(c, s, map[string]any{"path_pattern": pattern, "limit": 25})
	if asInt(first["files_scanned"]) != len(want)+1 {
		t.Errorf("files_scanned is %v, want the %d Markdown files under docs", first["files_scanned"], len(want)+1)
	}
	named := map[string]int{}
	for _, f := range listOf(first, "matching_files") {
		named[asString(f["path"])] = asInt(f["count"])
	}
	if fmt.Sprint(named) != fmt.Sprint(want) || asInt(first["matching_files_total"]) != len(want) {
		t.Errorf("the first page names %v, want %v", named, want)
	}
	seen, pages := map[string]int{}, 0
	for page := first; ; pages++ {
		for _, f := range listOf(page, "files") {
			for _, m := range listOf(f, "matches") {
				seen[fmt.Sprint(f["path"], ":", m["line"])]++
			}
		}
		next := asInt(page["next_offset"])
		if next == 0 || pages > 20 {
			break
		}
		page = locate3689(c, s, map[string]any{"path_pattern": pattern, "limit": 25, "offset": next, "release": asInt(first["release"])})
	}
	if pages == 0 || len(seen) != 4*len(want) {
		t.Errorf("%d further pages reached %d matches, want %d", pages, len(seen), 4*len(want))
	}
	for at, n := range seen {
		if n != 1 || !strings.HasPrefix(at, "docs/") || !strings.Contains(at, ".md:") {
			t.Errorf("%s was answered %d times", at, n)
		}
	}
	if all := locate3689(c, s, nil); asInt(all["matching_files_total"]) != len(want)+4 {
		t.Errorf("without a pattern the site has %v matching files, want %d", all["matching_files_total"], len(want)+4)
	}
}

// TestIssue3689_ThePatchChangesTheFilesLocateNames, for patterns of each form.
func TestIssue3689_ThePatchChangesTheFilesLocateNames(t *testing.T) {
	c := connect(t)
	s, _ := site3689(t, c)
	for _, pattern := range []string{"docs/part1/*.md", "**/*.css", "docs/**", "*.html"} {
		var found, changed []string
		for _, f := range listOf(locate3689(c, s, map[string]any{"path_pattern": pattern}), "matching_files") {
			found = append(found, asString(f["path"]))
		}
		dry := c.call("manage_site", map[string]any{
			"command": "patch", "site": s.name, "path_pattern": pattern, "dry_run": true,
			"edits": []map[string]any{{"find": phrase3689, "replace": "pier", "occurrence": "all"}},
		})
		for _, f := range listOf(dry, "files") {
			changed = append(changed, asString(f["path"]))
		}
		slices.Sort(found)
		slices.Sort(changed)
		if len(found) == 0 || !slices.Equal(found, changed) {
			t.Errorf("%s: locate names %v and patch would change %v", pattern, found, changed)
		}
	}
}

// TestIssue3689_APatternIsRefusedAsPatchRefusesIt: a pattern that cannot be
// read, and one beside a path that names one file.
func TestIssue3689_APatternIsRefusedAsPatchRefusesIt(t *testing.T) {
	c := connect(t)
	s, _ := site3689(t, c)
	for _, args := range []map[string]any{{"path_pattern": "docs/[a"}, {"path_pattern": "*.html", "path": "index.html"}} {
		said := map[string]string{}
		for command, more := range map[string]map[string]any{"locate": {"find": phrase3689}, "patch": {"edits": editOf(phrase3689, "pier")}} {
			call := map[string]any{"command": command, "site": s.name}
			for _, m := range []map[string]any{args, more} {
				for k, v := range m {
					call[k] = v
				}
			}
			said[command] = refused2539(t, c, "manage_site", call)
		}
		if said["locate"] != said["patch"] {
			t.Errorf("%v: locate is refused with %q and patch with %q", args, said["locate"], said["patch"])
		}
	}
}
