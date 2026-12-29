package sitetool

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

const (
	contentSite = "catalog-site"
	contentHome = "<h1>From $99</h1>\n"
)

// seededContent is a site with one release of a page, an image and a redirect.
func seededContent(t *testing.T) (*fixture, *Tool) {
	t.Helper()
	f := newFixture()
	call(t, f, admin(), Input{Command: CmdCreate, Name: contentSite})
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Files: []File{
		{Path: indexName, Content: new(contentHome)},
		{Path: "logo.bin", Content: new("AAEC"), Encoding: "base64"},
		{Path: "_redirects", Content: new("/a /b 301\n")},
	}})
	return f, f.tool
}

func editsOf(t *testing.T, find, replace string) []textpatch.Edit {
	t.Helper()
	var e textpatch.Edit
	raw, err := json.Marshal(map[string]string{"find": find, "replace": replace})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &e))
	return []textpatch.Edit{e}
}

func contentCallOK(t *testing.T, c *Tool, ctx context.Context, in Input) map[string]any { //nolint:revive // the fixture leads
	t.Helper()
	res, _, err := c.Handle(ctx, in)
	require.NoError(t, err)
	body := text(t, res)
	require.False(t, res.IsError, body)
	out := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(body), &out), body)
	return out
}

func contentRefused(t *testing.T, c *Tool, ctx context.Context, in Input) string { //nolint:revive // the fixture leads
	t.Helper()
	res, _, err := c.Handle(ctx, in)
	require.NoError(t, err, "a refusal is a result, never a protocol error")
	require.True(t, res.IsError, "expected a refusal, got %s", text(t, res))
	return text(t, res)
}

func TestContent_ReadsAFileWithAnAssetsFields(t *testing.T) {
	_, c := seededContent(t)
	got := contentCallOK(t, c, admin(), Input{Command: CmdGetContent, Site: contentSite, Path: indexName})
	assert.Equal(t, contentHome, got[textpatch.FieldContent])
	assert.EqualValues(t, 1, got[fieldRelease])
	assert.Equal(t, []any{contentSite, site.EnvDev, indexName}, []any{got[keySite], got[fieldEnv], got[fieldPath]}, "the answer names what was read")
	assert.Equal(t, "text/html; charset=utf-8", got[fieldType])

	for _, action := range []string{CmdOutline, CmdStats} {
		fields := contentCallOK(t, c, admin(), Input{Command: action, Site: contentSite, Path: indexName})
		assert.EqualValues(t, 1, fields[fieldRelease], action)
	}
	found := contentCallOK(t, c, admin(), Input{Command: CmdLocate, Site: contentSite, Path: indexName, Find: "$99"})
	assert.EqualValues(t, 1, found[textpatch.FieldCount])
}

func TestContent_ReadsATree(t *testing.T) {
	_, c := seededContent(t)
	list := contentCallOK(t, c, admin(), Input{Command: CmdOutline, Site: contentSite})
	assert.EqualValues(t, 3, list["total"])
	assert.Len(t, list["files"], 3)

	stats := contentCallOK(t, c, admin(), Input{Command: CmdStats, Site: contentSite})
	assert.EqualValues(t, 3, stats["total"])

	found := contentCallOK(t, c, admin(), Input{Command: CmdLocate, Site: contentSite, Find: "$99"})
	assert.Len(t, found["files"], 1)
	assert.EqualValues(t, 2, found["files_scanned"])
	assert.EqualValues(t, 1, found["files_skipped"])
}

func TestContent_PatchAndDiff(t *testing.T) {
	f, c := seededContent(t)
	dry := contentCallOK(t, c, admin(), Input{Command: CmdPatch, Site: contentSite, Path: indexName, DryRun: true, Edits: editsOf(t, "$99", "$89")})
	assert.Equal(t, true, dry["dry_run"])
	assert.EqualValues(t, 1, dry[fieldRelease])

	done := contentCallOK(t, c, admin(), Input{Command: CmdPatch, Site: contentSite, Path: indexName, Edits: editsOf(t, "$99", "$89")})
	assert.EqualValues(t, 2, done[fieldRelease])
	assert.Equal(t, "1 edit via patch", done["note"], "a patch with no summary still reads as a change")
	assert.NotContains(t, done, textpatch.FieldContent, "the body does not cross the wire")
	st, err := f.tool.Service.Find(admin(), contentSite)
	require.NoError(t, err)
	assert.Equal(t, "1 edit via patch", f.store.releases[st.ID][0].Note)

	same := contentCallOK(t, c, admin(), Input{Command: CmdPatch, Site: contentSite, Path: indexName, Note: "none", Edits: editsOf(t, "$89", "$89")})
	assert.Equal(t, true, same["unchanged"])

	fileDiff := contentCallOK(t, c, admin(), Input{Command: CmdDiff, Site: contentSite, Path: indexName})
	assert.Contains(t, fileDiff[textpatch.FieldDiff], "+<h1>From $89</h1>")
	assert.EqualValues(t, 1, fileDiff["from_version"])

	treeDiff := contentCallOK(t, c, admin(), Input{Command: CmdDiff, Site: contentSite, FromVersion: 1, ToVersion: 2})
	assert.Equal(t, []any{indexName}, treeDiff["changed"])
}

func TestContent_Refusals(t *testing.T) {
	f, c := seededContent(t)
	stranger := ctxAs("stranger@example.com", false, "")

	assert.Contains(t, contentRefused(t, c, admin(), Input{Command: CmdGetContent, Path: indexName}), "site is required")
	assert.Contains(t, contentRefused(t, c, admin(), Input{Command: CmdGetContent, Site: contentSite, Path: "../x"}), "x")
	for name, in := range map[string]Input{
		"a pattern": {PathPattern: "*.html"}, "an offset": {Offset: 2}, "a release": {Release: 1}, "a limit": {Limit: 3},
	} {
		in.Command, in.Site, in.Path = CmdGetContent, contentSite, "/"+indexName
		assert.Contains(t, contentRefused(t, c, admin(), in), "folder", name)
	}

	t.Run("no access", func(t *testing.T) {
		msg := contentRefused(t, c, stranger, Input{Command: CmdGetContent, Site: contentSite, Path: indexName})
		assert.NotContains(t, msg, "$99")
	})
	t.Run("a stale base keeps the edit grammar's code", func(t *testing.T) {
		msg := contentRefused(t, c, admin(), Input{Command: CmdPatch, Site: contentSite, Path: indexName, BaseVersion: 9, Edits: editsOf(t, "$99", "$1")})
		assert.Contains(t, msg, textpatch.CodeStaleBase)
	})
	t.Run("losing a race reads the same as a stale base", func(t *testing.T) {
		res := fail(site.ErrStale)
		assert.True(t, res.IsError)
		assert.Contains(t, text(t, res), textpatch.CodeStaleBase)
	})
	t.Run("sites turned off", func(t *testing.T) {
		off := false
		f.tool.Service.Config.Enabled = &off
		defer func() { f.tool.Service.Config.Enabled = nil }()
		assert.Contains(t, contentRefused(t, c, admin(), Input{Command: CmdGetContent, Site: contentSite, Path: indexName}), "turned off")
	})
}

// A read of a tree that cannot be served reports why, for every action a tree
// answers.
func TestContent_ATreeThatCannotBeRead(t *testing.T) {
	_, c := seededContent(t)
	stranger := ctxAs("stranger@example.com", false, "")
	for _, action := range []string{CmdLocate, CmdOutline, CmdStats, CmdDiff} {
		msg := contentRefused(t, c, stranger, Input{Command: action, Site: contentSite, Find: "x"})
		assert.NotEmpty(t, msg, action)
	}
	assert.NotEmpty(t, contentRefused(t, c, admin(), Input{Command: CmdLocate, Site: contentSite, Path: indexName, Section: "No such section", Find: "x"}))
	assert.NotEmpty(t, contentRefused(t, c, admin(), Input{Command: CmdDiff, Site: contentSite, FromVersion: 8, ToVersion: 9}))
}

func TestPublish_WithABaseOverlaysAndDeletes(t *testing.T) {
	f, c := seededContent(t)
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Base: 1, Files: []File{
		{Path: "added.html", Content: new("<p>added</p>\n")},
		{Path: "logo.bin", Delete: true},
	}})
	list := contentCallOK(t, c, admin(), Input{Command: CmdOutline, Site: contentSite})
	assert.EqualValues(t, 3, list["total"], "the page, the new file and the redirect map")
}

func TestPublish_AFileEntryMustSayWhatItIs(t *testing.T) {
	f, _ := seededContent(t)
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Base: 1, Files: []File{{Path: "a.html"}}}), "content is required unless delete is true or content_ref names a resource")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Base: 1, Files: []File{{Path: "a.html", Content: new("x"), Delete: true}}}), "not both")
}

// One call edits several files as one release, or none of them (#2948).
func TestContent_PatchesSeveralFiles(t *testing.T) {
	f, c := seededContent(t)
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Files: []File{
		{Path: indexName, Content: new(contentHome)}, {Path: "about.html", Content: new("<h1>About</h1>\n")}, {Path: "site.css", Content: new("h1{color:red}")},
	}})
	ctx := admin()
	patch := func(in Input) Input {
		in.Command = CmdPatch
		if in.Site == "" {
			in.Site = contentSite
		}
		return in
	}
	dry := contentCallOK(t, c, ctx, patch(Input{DryRun: true, Edits: editsOf(t, "<h1>", "<h1 class=top>")}))
	assert.EqualValues(t, 2, dry["files_changed"])
	assert.EqualValues(t, 1, dry["files_unmatched"])
	release := dry[fieldRelease]

	done := contentCallOK(t, c, ctx, patch(Input{PathPattern: "*.html", Edits: editsOf(t, "<h1>", "<h1 class=top>")}))
	assert.EqualValues(t, 2, done["files_changed"])
	first := int(done[fieldRelease].(float64)) //nolint:errcheck // the fixture's answer
	assert.NotNil(t, release)

	both := contentCallOK(t, c, ctx, patch(Input{BaseVersion: first, FileEdits: []sitepatch.FileEdits{
		{Path: "about.html", Edits: editsOf(t, "About", "Us")}, {Path: "site.css", Edits: editsOf(t, "red", "blue")},
	}}))
	assert.EqualValues(t, first+1, both[fieldRelease], "two files, one release")

	for name, in := range map[string]Input{
		"stale base":   {ContentArgs: ContentArgs{BaseVersion: first, Edits: editsOf(t, "<h1", "<h2")}},
		"one no match": {ContentArgs: ContentArgs{FileEdits: []sitepatch.FileEdits{{Path: "about.html", Edits: editsOf(t, "Us", "We")}, {Path: "site.css", Edits: editsOf(t, "absent", "x")}}}},
		"one file":     {Path: indexName, PathPattern: "*", ContentArgs: ContentArgs{Edits: editsOf(t, "a", "b")}},
		"rendered":     {Rendered: new(true), ContentArgs: ContentArgs{Edits: editsOf(t, "<h1", "<h2")}},
		"no such site": {Site: "nope", ContentArgs: ContentArgs{Edits: editsOf(t, "a", "b")}},
	} {
		contentRefused(t, c, ctx, patch(in))
		now := contentCallOK(t, c, ctx, Input{Command: CmdStats, Site: contentSite})
		assert.EqualValues(t, first+1, now[fieldRelease], name)
	}
	same := contentCallOK(t, c, ctx, patch(Input{Edits: editsOf(t, "blue", "blue")}))
	assert.Equal(t, true, same["unchanged"])
}

func TestContent_ReadsAFolderWhole(t *testing.T) {
	_, c := seededContent(t)
	in := Input{Command: CmdGetContent, Site: contentSite}
	got := contentCallOK(t, c, admin(), in)
	assert.EqualValues(t, 1, got[fieldRelease])
	assert.EqualValues(t, 3, got["total"])
	assert.Equal(t, false, got[textpatch.FieldTruncated])
	assert.NotContains(t, got, "next_offset")
	assert.Equal(t, []any{"logo.bin"}, pathsOf(t, got["skipped"]))
	assert.Equal(t, []any{"_redirects", indexName}, pathsOf(t, got["files"]))

	in.PathPattern = "*.html"
	assert.Equal(t, []any{indexName}, pathsOf(t, contentCallOK(t, c, admin(), in)["files"]))
	empty := contentCallOK(t, c, admin(), Input{Command: CmdGetContent, Site: contentSite, Path: "none/"})
	assert.Equal(t, []any{}, empty["files"])

	in.PathPattern = "["
	assert.Contains(t, contentRefused(t, c, admin(), in), "path_pattern")
	assert.Contains(t, contentRefused(t, c, admin(), Input{Command: CmdGetContent, Site: contentSite, Section: "Intro"}), "one file")
}

// A model's answer stays within its result budget and says how to go on.
func TestContent_AFolderPastTheBudgetIsFollowed(t *testing.T) {
	f, c := seededContent(t)
	files := make([]File, 0, 30)
	for i := range 30 {
		files = append(files, File{Path: fmt.Sprintf("d/%02d.txt", i), Content: new(strings.Repeat("x", 1000))})
	}
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Files: files})
	ctx := mcpcontext.WithResultBudget(admin(), 12<<10)
	seen := 0
	in := Input{Command: CmdGetContent, Site: contentSite, Path: "d/"}
	for range 10 {
		got := contentCallOK(t, c, ctx, in)
		seen += len(pathsOf(t, got["files"]))
		if more, _ := got[textpatch.FieldTruncated].(bool); !more {
			break
		}
		next, _ := got["next_offset"].(float64)
		release, _ := got[fieldRelease].(float64)
		in.Offset, in.Release = int(next), int(release)
		assert.Contains(t, got[fieldMessage], fmt.Sprintf("offset %d and release %d", in.Offset, in.Release))
	}
	assert.Equal(t, 30, seen)
	assert.Positive(t, in.Offset)
}

func pathsOf(t *testing.T, list any) []any {
	t.Helper()
	entries, ok := list.([]any)
	require.True(t, ok)
	out := make([]any, 0, len(entries))
	for _, e := range entries {
		m, _ := e.(map[string]any)
		out = append(out, m["path"])
	}
	return out
}

// changedLayout is a site whose layout changed twice: release 2 indents it, and
// release 3 changes a word of it.
func changedLayout(t *testing.T) (*fixture, *Tool) {
	t.Helper()
	f, c := seededContent(t)
	layout := func(indent, word string) File {
		return File{Path: "_layouts/default.html", Content: new("<body>\n" + indent + "{{ content }}\n" + indent + "<footer>Open " + word + "</footer>\n</body>\n")}
	}
	page := func(title string) *string { return new("---\nlayout: default\n---\n<h1>" + title + "</h1>\n") }
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Files: []File{
		layout("", "daily"), {Path: indexName, Content: page("Home")}, {Path: "about.html", Content: page("About")}, {Path: "_redirects", Content: new("/a /b 301\n")},
	}})
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Base: 2, Files: []File{layout("    ", "daily")}})
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Base: 3, Files: []File{layout("    ", "weekly")}})
	return f, c
}

// TestCompare_ALayoutChange holds #3571 at the tool: a layout that is only
// indented leaves every page whitespace alone, and one that changes a word shows
// it on each page.
func TestCompare_ALayoutChange(t *testing.T) {
	f, _ := changedLayout(t)
	ask := func(in Input) map[string]any {
		in.Command, in.Site = CmdCompare, contentSite
		return call(t, f, admin(), in)
	}
	indented := ask(Input{From: "2", To: "3"})
	assert.Equal(t, map[string]any{"different": 0.0, "added": 0.0, "removed": 0.0, "whitespace": 2.0, "identical": 0.0}, indented["counts"])
	assert.Equal(t, []any{}, indented["redirects_added"])

	worded := ask(Input{})
	assert.Equal(t, map[string]any{"site": contentSite, "environment": site.EnvDev, "release": 4.0}, worded["to"])
	assert.Equal(t, map[string]any{"site": contentSite, "release": 3.0}, worded["from"])
	assert.Equal(t, []any{"about.html", indexName}, pathsOf(t, worded["pages"]))
	raw, err := json.Marshal(worded["pages"])
	require.NoError(t, err)
	assert.Contains(t, string(raw), "Open daily")
	assert.Contains(t, string(raw), "Open weekly")

	assert.Equal(t, []any{"about.html"}, pathsOf(t, ask(Input{PathPattern: "about*"})["pages"]))
	assert.Equal(t, []any{}, ask(Input{Change: "added"})["pages"])
	first := ask(Input{Limit: 1})
	assert.EqualValues(t, 1, first["next_offset"])
	assert.Equal(t, []any{indexName}, pathsOf(t, ask(Input{Limit: 1, Offset: 1})["pages"]))

	for _, in := range []Input{{From: "nope!"}, {To: "nope!"}, {From: "9"}, {Change: "moved"}} {
		in.Command, in.Site = CmdCompare, contentSite
		assert.NotEmpty(t, refusal(t, f, admin(), in))
	}
	other := ctxAs("other@example.com", false, "")
	assert.NotContains(t, refusal(t, f, other, Input{Command: CmdCompare, Site: contentSite}), "Open", "someone who cannot read the site reads no page text")
}

// TestContent_DiffOfAPageAsServed: diff with rendered is one page's whole diff.
func TestContent_DiffOfAPageAsServed(t *testing.T) {
	_, c := changedLayout(t)
	in := Input{Command: CmdDiff, Site: contentSite, Path: indexName, Rendered: new(true)}
	got := contentCallOK(t, c, admin(), in)
	assert.EqualValues(t, 3, got["from_version"])
	assert.EqualValues(t, 4, got["to_version"])
	assert.Equal(t, "different", got["change"])
	assert.Contains(t, got[textpatch.FieldDiff], "-    <footer>Open daily</footer>\n+    <footer>Open weekly</footer>")
	assert.Equal(t, false, got[textpatch.FieldTruncated])
	in.FromVersion, in.ToVersion = 2, 3
	assert.Equal(t, "whitespace", contentCallOK(t, c, admin(), in)["change"])

	image := Input{Command: CmdDiff, Site: contentSite, Path: "logo.bin", Rendered: new(true), FromVersion: 1, ToVersion: 2}
	assert.Contains(t, contentCallOK(t, c, admin(), image)[fieldMessage], "Not a text file")
	in.Path = ""
	assert.Contains(t, contentRefused(t, c, admin(), in), "compare lists every page")
	in.Path = indexName
	assert.NotContains(t, contentRefused(t, c, ctxAs("other@example.com", false, ""), in), "Open")
}

// TestContent_LocateUnderAPathPattern holds #3689: the pattern decides which
// files are read, counted and paged, and the first page names every one with a
// match.
func TestContent_LocateUnderAPathPattern(t *testing.T) {
	f, c := seededContent(t)
	files := make([]File, 0, 6)
	files = append(files, File{Path: "main.go", Content: new("word word\n")})
	for i := range 4 {
		files = append(files, File{Path: fmt.Sprintf("docs/%d.md", i), Content: new("word\nword\nword\n")})
	}
	files = append(files, File{Path: "docs/none.md", Content: new("nothing\n")})
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Files: files})
	in := Input{Command: CmdLocate, Site: contentSite, PathPattern: "docs/**/*.md", Limit: 5, Find: "word"}
	first := contentCallOK(t, c, admin(), in)
	assert.EqualValues(t, 12, first[textpatch.FieldCount])
	assert.EqualValues(t, 5, first["files_scanned"], "only the Markdown is read")
	assert.Equal(t, []any{"docs/0.md", "docs/1.md", "docs/2.md", "docs/3.md"}, pathsOf(t, first["matching_files"]))
	assert.EqualValues(t, 4, first["matching_files_total"])
	entry, _ := first["matching_files"].([]any)[3].(map[string]any)
	assert.EqualValues(t, 3, entry["count"])

	seen := matchesOn(t, first)
	for page := first; page["next_offset"] != nil; {
		next, _ := page["next_offset"].(float64)
		release, _ := page[fieldRelease].(float64)
		in.Offset, in.Release = int(next), int(release)
		page = contentCallOK(t, c, admin(), in)
		assert.NotContains(t, page, "matching_files", "said once")
		seen += matchesOn(t, page)
	}
	assert.Equal(t, 12, seen)

	in.Offset, in.Release = 0, 0
	dry := contentCallOK(t, c, admin(), Input{
		Command: CmdPatch, Site: contentSite, PathPattern: in.PathPattern, DryRun: true,
		Edits: []textpatch.Edit{{Find: "word", Replace: "term", Occurrence: "all"}},
	})
	assert.Equal(t, pathsOf(t, first["matching_files"]), pathsOf(t, dry["files"]), "locate names what a patch would change")

	patch := Input{Command: CmdPatch, Site: contentSite, PathPattern: "[", Edits: editsOf(t, "a", "b")}
	in.PathPattern = "["
	assert.Equal(t, contentRefused(t, c, admin(), patch), contentRefused(t, c, admin(), in))
	in.PathPattern, in.Path = "*.md", "docs/0.md"
	patch.PathPattern, patch.Path = in.PathPattern, in.Path
	assert.Equal(t, contentRefused(t, c, admin(), patch), contentRefused(t, c, admin(), in))
}

// matchesOn counts the matches one page of a locate carries.
func matchesOn(t *testing.T, page map[string]any) int {
	t.Helper()
	files, ok := page["files"].([]any)
	require.True(t, ok)
	n := 0
	for _, f := range files {
		entry, _ := f.(map[string]any)
		matches, _ := entry["matches"].([]any)
		n += len(matches)
	}
	return n
}

// TestContent_AnArgumentOfAnotherCommandIsRefused holds that a content command
// says what it does not read, and does nothing.
func TestContent_AnArgumentOfAnotherCommandIsRefused(t *testing.T) {
	f, c := seededContent(t)
	send := func(raw string) string {
		var in Input
		require.NoError(t, json.Unmarshal([]byte(raw), &in))
		res, _, err := c.HandleRequest(admin(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: json.RawMessage(raw)}}, in)
		require.NoError(t, err)
		return text(t, res)
	}
	assert.Contains(t, send(`{"command":"patch","site":"catalog-site","path":"index.html","rendered":false,"edits":[{"find":"$99","replace":"$1"}]}`), "patch does not take rendered")
	assert.Contains(t, send(`{"command":"locate","site":"catalog-site","find":"$99","hostname":"x.example","dry_run":true}`), "locate does not take dry_run and hostname")
	st, err := f.tool.Service.Find(admin(), contentSite)
	require.NoError(t, err)
	assert.Len(t, f.store.releases[st.ID], 1, "nothing was written")
	assert.Contains(t, send(`{"command":"locate","site":"catalog-site","find":"$99","hostname":null}`), `"count":1`)

	props, _ := schema()[keyProps].(map[string]any)
	for command, reads := range contentReads {
		for _, name := range append(slices.Clone(contentCommon), reads...) {
			assert.Contains(t, props, name, command)
		}
	}
}
