package sitetree

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

func TestNewOutputs_IsBounded(t *testing.T) {
	many := make([]site.File, 0, MaxOutputs+5)
	for i := range MaxOutputs + 5 {
		many = append(many, site.File{Path: fmt.Sprintf("p%d", i)})
	}
	out := NewOutputs(many[:1], many, []string{"gone"})
	assert.Equal(t, []string{"p0"}, out.Changed)
	assert.Len(t, out.Added, MaxOutputs-1)
	assert.Empty(t, out.Removed)
	assert.True(t, out.Truncated)

	none := NewOutputs(nil, nil, nil)
	assert.NotNil(t, none.Added)
	assert.NotNil(t, none.Changed)
	assert.NotNil(t, none.Removed)
	assert.False(t, none.Truncated)
}

// #3094: the pages made from content are counted in full and listed up to the
// limit, and an empty list is [] in JSON.
func TestNewContentPages(t *testing.T) {
	pages := make([]string, 0, MaxOutputs+3)
	for i := range MaxOutputs + 3 {
		pages = append(pages, fmt.Sprintf("blog/p%d/index.html", i))
	}
	got := NewContentPages("dev", []string{"posts"}, []string{"post.html"}, pages, []string{"blog/gone/index.html"})
	assert.Equal(t, MaxOutputs+3, got.Total)
	assert.Len(t, got.Pages, MaxOutputs)
	assert.Equal(t, []string{"blog/gone/index.html"}, got.Removed)
	assert.True(t, got.Truncated)

	none := NewContentPages("dev", nil, nil, nil, nil)
	raw, err := json.Marshal(none)
	assert.NoError(t, err)
	assert.JSONEq(t, `{"environment":"dev","collections":[],"templates":[],"pages":[],"total":0,"removed":[]}`, string(raw))
	assert.False(t, none.Truncated)
}

func TestCollect_ReportsUpToTheLimit(t *testing.T) {
	match := func(n int) []textpatch.Match { return make([]textpatch.Match, n) }
	var got TreeMatches
	got.Collect([]*FileMatches{nil, {Path: "a", Count: 2, Matches: match(2)}, {Path: "b", Count: 3, Matches: match(3)}, {Path: "c", Count: 1, Matches: match(1)}}, 3)
	assert.Equal(t, 6, got.Count)
	assert.True(t, got.Truncated)
	assert.Len(t, got.Files, 2)
	assert.Len(t, got.Files[1].Matches, 1)
	assert.True(t, got.Files[1].Truncated)

	var empty TreeMatches
	empty.Collect(nil, 0)
	assert.NotNil(t, empty.Files)
}

// Delta is what a tree changes from another and the paths it no longer holds;
// ChangedPaths is both as paths.
func TestDeltaIsWhatATreeChanges(t *testing.T) {
	base := []site.File{{Path: "a", SHA256: "1"}, {Path: "b", SHA256: "2"}, {Path: "c", SHA256: "3"}, {Path: "e", SHA256: "5", ContentType: "text/plain"}}
	target := []site.File{{Path: "a", SHA256: "1"}, {Path: "b", SHA256: "9"}, {Path: "d", SHA256: "4"}, {Path: "e", SHA256: "5", ContentType: "text/html"}}
	changed, removed := Delta(base, target)
	got := make([]string, 0, len(changed))
	for _, f := range changed {
		got = append(got, f.Path)
	}
	assert.Equal(t, []string{"b", "d", "e"}, got)
	assert.Equal(t, []string{"c"}, removed)
	assert.Equal(t, []string{"c", "b", "d", "e"}, ChangedPaths(base, target))
	changed, removed = Delta(base, base)
	assert.Empty(t, changed)
	assert.NotNil(t, changed, "no change is [], never null")
	assert.Empty(t, removed)
}

// #3094: a dry run on a site with content folders lists the pages made from
// content apart, never as removed, and counts only the release's own pages; a
// page made from content now whose record is gone is removed and named so.
func TestDryRun_ListsContentPagesApart(t *testing.T) {
	file := func(p, sum string) site.File { return site.File{Path: p, SHA256: sum} }
	release := []site.File{file("about.html", "1"), file("blog/a/index.html", "static"), file("blog/b/index.html", "static")}

	n, out := DryRun("dev", release, release[:1], nil)
	assert.Equal(t, 2, n, "with no content render, as before")
	assert.Equal(t, []string{"blog/a/index.html", "blog/b/index.html"}, out.Removed)
	assert.Nil(t, out.FromContent)

	made := &ContentPreview{
		Files: []site.File{file("about.html", "1"), file("blog/a/index.html", "rec"), file("blog/b/index.html", "rec")},
		Pages: []string{"blog/a/index.html", "blog/b/index.html"}, Collections: []string{"posts"}, Templates: []string{"post.html"},
	}
	n, out = DryRun("dev", release, release[:1], made)
	assert.Zero(t, n)
	assert.Empty(t, out.Removed)
	assert.Empty(t, out.Changed)
	assert.Equal(t, &ContentPages{
		Environment: "dev", Collections: []string{"posts"}, Templates: []string{"post.html"},
		Pages: []string{"blog/a/index.html", "blog/b/index.html"}, Total: 2, Removed: []string{},
	}, out.FromContent)

	made.Served = []site.File{file("about.html", "1"), file("contact.html", "2"), file("blog/a/index.html", "rec"), file("blog/b/index.html", "rec"), file("blog/old/index.html", "rec")}
	made.WasContent = []string{"blog/a/index.html", "blog/b/index.html", "blog/old/index.html"}
	n, out = DryRun("dev", release, release[:1], made)
	assert.Equal(t, 1, n, "contact.html, the release's own")
	assert.Equal(t, []string{"blog/old/index.html", "contact.html"}, out.Removed)
	assert.Equal(t, []string{"blog/old/index.html"}, out.FromContent.Removed)
}

// TestFiles_ListsTheReleaseRecordsFilesAmongTheStored: a folder lists what is
// beneath it by path, and the root also lists the files a release keeps as
// its record.
func TestFiles_ListsTheReleaseRecordsFilesAmongTheStored(t *testing.T) {
	rel := &site.Release{Redirects: []site.Redirect{{From: "/a", To: "/b", Status: 301}}}
	stored := []site.File{{Path: "img/logo.svg"}, {Path: "index.html"}, {Path: "about/index.html"}}
	paths := func(prefix string) []string {
		files := Files(rel, stored, prefix)
		out := make([]string, 0, len(files))
		for _, f := range files {
			out = append(out, f.Path)
		}
		return out
	}
	assert.Equal(t, []string{"_redirects", "about/index.html", "img/logo.svg", "index.html"}, paths(""))
	assert.Equal(t, []string{"img/logo.svg"}, paths("img/"))
	assert.Empty(t, paths("none/"))
	assert.Equal(t, stored[1], Index(stored)["index.html"])
}
