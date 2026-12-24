package sitetool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	portalkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

const (
	contentSite = "catalog-site"
	contentHome = "<h1>From $99</h1>\n"
	homeTarget  = site.RefPrefix + contentSite + "/default/index.html"
	treeTarget  = site.RefPrefix + contentSite + "/default"
)

// seededContent is a site with one release of a page, an image and a redirect.
func seededContent(t *testing.T) (*fixture, *Content) {
	t.Helper()
	f := newFixture()
	call(t, f, admin(), Input{Command: CmdCreate, Name: contentSite})
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Files: []File{
		{Path: indexName, Content: new(contentHome)},
		{Path: "logo.bin", Content: new("AAEC"), Encoding: "base64"},
		{Path: "_redirects", Content: new("/a /b 301\n")},
	}})
	return f, &Content{Service: f.tool.Service, Compare: f.tool.Compare, ToolAllowed: func(string) bool { return true }}
}

func editsOf(t *testing.T, find, replace string) []textpatch.Edit {
	t.Helper()
	var e textpatch.Edit
	raw, err := json.Marshal(map[string]string{"find": find, "replace": replace})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &e))
	return []textpatch.Edit{e}
}

func contentCallOK(t *testing.T, c *Content, ctx context.Context, in portalkit.SiteContentInput) map[string]any { //nolint:revive // the fixture leads
	t.Helper()
	res, _, err := c.Handle(ctx, in)
	require.NoError(t, err)
	body := text(t, res)
	require.False(t, res.IsError, body)
	out := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(body), &out), body)
	return out
}

func contentRefusal(t *testing.T, c *Content, ctx context.Context, in portalkit.SiteContentInput) string { //nolint:revive // the fixture leads
	t.Helper()
	res, _, err := c.Handle(ctx, in)
	require.NoError(t, err, "a refusal is a result, never a protocol error")
	require.True(t, res.IsError, "expected a refusal, got %s", text(t, res))
	return text(t, res)
}

func TestContent_ReadsAFileWithAnAssetsFields(t *testing.T) {
	_, c := seededContent(t)
	got := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionGetContent, Target: homeTarget})
	assert.Equal(t, contentHome, got[textpatch.FieldContent])
	assert.EqualValues(t, 1, got[fieldVersion])
	assert.Equal(t, homeTarget, got[fieldRef], "the answer names what was read")
	assert.Equal(t, "text/html; charset=utf-8", got[fieldType])

	for _, action := range []string{actionOutline, actionStats} {
		fields := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: action, Target: homeTarget})
		assert.EqualValues(t, 1, fields[fieldVersion], action)
	}
	found := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionLocate, Target: homeTarget, Find: "$99"})
	assert.EqualValues(t, 1, found[textpatch.FieldCount])
}

func TestContent_ReadsATree(t *testing.T) {
	_, c := seededContent(t)
	list := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionOutline, Target: treeTarget})
	assert.EqualValues(t, 3, list["total"])
	assert.Len(t, list["files"], 3)

	stats := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionStats, Target: treeTarget})
	assert.EqualValues(t, 3, stats["total"])

	found := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionLocate, Target: treeTarget, Find: "$99"})
	assert.Len(t, found["files"], 1)
	assert.EqualValues(t, 2, found["files_scanned"])
	assert.EqualValues(t, 1, found["files_skipped"])
}

func TestContent_PatchAndDiff(t *testing.T) {
	f, c := seededContent(t)
	dry := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionPatch, Target: homeTarget, Edits: editsOf(t, "$99", "$89"), DryRun: true})
	assert.Equal(t, true, dry["dry_run"])
	assert.EqualValues(t, 1, dry[fieldVersion])

	done := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionPatch, Target: homeTarget, Edits: editsOf(t, "$99", "$89")})
	assert.EqualValues(t, 2, done[fieldVersion])
	assert.Equal(t, "1 edit via patch", done["change_summary"], "a patch with no summary still reads as a change")
	assert.NotContains(t, done, textpatch.FieldContent, "the body does not cross the wire")
	st, err := f.tool.Service.Find(admin(), contentSite)
	require.NoError(t, err)
	assert.Equal(t, "1 edit via patch", f.store.releases[st.ID][0].Note)

	same := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionPatch, Target: homeTarget, Edits: editsOf(t, "$89", "$89"), ChangeSummary: "none"})
	assert.Equal(t, true, same["unchanged"])

	fileDiff := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionDiff, Target: homeTarget})
	assert.Contains(t, fileDiff[textpatch.FieldDiff], "+<h1>From $89</h1>")
	assert.EqualValues(t, 1, fileDiff["from_version"])

	treeDiff := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionDiff, Target: treeTarget, FromVersion: 1, ToVersion: 2})
	assert.Equal(t, []any{indexName}, treeDiff["changed"])
}

func TestContent_Refusals(t *testing.T) {
	f, c := seededContent(t)
	stranger := ctxAs("stranger@example.com", false, "")

	assert.Contains(t, contentRefusal(t, c, admin(), portalkit.SiteContentInput{Action: "share", Target: homeTarget}), "does not apply to a site file")
	assert.Contains(t, contentRefusal(t, c, admin(), portalkit.SiteContentInput{Action: actionGetContent, Target: site.RefPrefix + contentSite}), "<environment>")

	t.Run("no access", func(t *testing.T) {
		msg := contentRefusal(t, c, stranger, portalkit.SiteContentInput{Action: actionGetContent, Target: homeTarget})
		assert.NotContains(t, msg, "$99")
	})
	t.Run("a stale base keeps the edit grammar's code", func(t *testing.T) {
		msg := contentRefusal(t, c, admin(), portalkit.SiteContentInput{Action: actionPatch, Target: homeTarget, BaseVersion: 9, Edits: editsOf(t, "$99", "$1")})
		assert.Contains(t, msg, textpatch.CodeStaleBase)
	})
	t.Run("losing a race reads the same as a stale base", func(t *testing.T) {
		res := fail(site.ErrStale)
		assert.True(t, res.IsError)
		assert.Contains(t, text(t, res), textpatch.CodeStaleBase)
	})
	t.Run("a persona without manage_site cannot write, and can still read", func(t *testing.T) {
		denied := &Content{Service: f.tool.Service, ToolAllowed: func(string) bool { return false }}
		assert.Contains(t, contentRefusal(t, denied, admin(), portalkit.SiteContentInput{Action: actionPatch, Target: homeTarget, Edits: editsOf(t, "$99", "$1")}), "manage_site")
		contentCallOK(t, denied, admin(), portalkit.SiteContentInput{Action: actionGetContent, Target: homeTarget})
	})
	t.Run("with no persona check bound a write is refused", func(t *testing.T) {
		unbound := &Content{Service: f.tool.Service}
		assert.Contains(t, contentRefusal(t, unbound, admin(), portalkit.SiteContentInput{Action: actionPatch, Target: homeTarget, Edits: editsOf(t, "$99", "$1")}), "manage_site")
	})
	t.Run("sites turned off", func(t *testing.T) {
		off := false
		f.tool.Service.Config.Enabled = &off
		defer func() { f.tool.Service.Config.Enabled = nil }()
		assert.Contains(t, contentRefusal(t, c, admin(), portalkit.SiteContentInput{Action: actionGetContent, Target: homeTarget}), "turned off")
	})
}

// A read of a tree that cannot be served reports why, for every action a tree
// answers.
func TestContent_ATreeThatCannotBeRead(t *testing.T) {
	_, c := seededContent(t)
	stranger := ctxAs("stranger@example.com", false, "")
	for _, action := range []string{actionLocate, actionOutline, actionStats, actionDiff} {
		msg := contentRefusal(t, c, stranger, portalkit.SiteContentInput{Action: action, Target: treeTarget, Find: "x"})
		assert.NotEmpty(t, msg, action)
	}
	assert.NotEmpty(t, contentRefusal(t, c, admin(), portalkit.SiteContentInput{Action: actionLocate, Target: homeTarget, Section: "No such section", Find: "x"}))
	assert.NotEmpty(t, contentRefusal(t, c, admin(), portalkit.SiteContentInput{Action: actionDiff, Target: treeTarget, FromVersion: 8, ToVersion: 9}))
}

func TestPublish_WithABaseOverlaysAndDeletes(t *testing.T) {
	f, c := seededContent(t)
	call(t, f, admin(), Input{Command: CmdPublish, Site: contentSite, Base: 1, Files: []File{
		{Path: "added.html", Content: new("<p>added</p>\n")},
		{Path: "logo.bin", Delete: true},
	}})
	list := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionOutline, Target: treeTarget})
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
	patch := func(in portalkit.SiteContentInput) portalkit.SiteContentInput {
		in.Action = actionPatch
		if in.Target == "" {
			in.Target = treeTarget
		}
		return in
	}
	dry := contentCallOK(t, c, ctx, patch(portalkit.SiteContentInput{Edits: editsOf(t, "<h1>", "<h1 class=top>"), DryRun: true}))
	assert.EqualValues(t, 2, dry["files_changed"])
	assert.EqualValues(t, 1, dry["files_unmatched"])
	release := dry[fieldVersion]

	done := contentCallOK(t, c, ctx, patch(portalkit.SiteContentInput{PathPattern: "*.html", Edits: editsOf(t, "<h1>", "<h1 class=top>")}))
	assert.EqualValues(t, 2, done["files_changed"])
	first := int(done[fieldVersion].(float64)) //nolint:errcheck // the fixture's answer
	assert.NotNil(t, release)

	both := contentCallOK(t, c, ctx, patch(portalkit.SiteContentInput{BaseVersion: first, Files: []sitepatch.FileEdits{
		{Path: "about.html", Edits: editsOf(t, "About", "Us")}, {Path: "site.css", Edits: editsOf(t, "red", "blue")},
	}}))
	assert.EqualValues(t, first+1, both[fieldVersion], "two files, one release")

	for name, in := range map[string]portalkit.SiteContentInput{
		"stale base":   {BaseVersion: first, Edits: editsOf(t, "<h1", "<h2")},
		"one no match": {Files: []sitepatch.FileEdits{{Path: "about.html", Edits: editsOf(t, "Us", "We")}, {Path: "site.css", Edits: editsOf(t, "absent", "x")}}},
		"one file":     {Target: homeTarget, PathPattern: "*", Edits: editsOf(t, "a", "b")},
		"rendered":     {Rendered: true, Edits: editsOf(t, "<h1", "<h2")},
		"no such site": {Target: site.RefPrefix + "nope/default", Edits: editsOf(t, "a", "b")},
	} {
		contentRefusal(t, c, ctx, patch(in))
		now := contentCallOK(t, c, ctx, portalkit.SiteContentInput{Action: actionStats, Target: treeTarget})
		assert.EqualValues(t, first+1, now[fieldVersion], name)
	}
	same := contentCallOK(t, c, ctx, patch(portalkit.SiteContentInput{Edits: editsOf(t, "blue", "blue")}))
	assert.Equal(t, true, same["unchanged"])
}

func TestContent_ReadsAFolderWhole(t *testing.T) {
	_, c := seededContent(t)
	in := portalkit.SiteContentInput{Action: actionGetContent, Target: treeTarget}
	got := contentCallOK(t, c, admin(), in)
	assert.EqualValues(t, 1, got[fieldVersion])
	assert.EqualValues(t, 3, got["total"])
	assert.Equal(t, false, got[textpatch.FieldTruncated])
	assert.NotContains(t, got, "next_offset")
	assert.Equal(t, []any{"logo.bin"}, pathsOf(t, got["skipped"]))
	assert.Equal(t, []any{"_redirects", indexName}, pathsOf(t, got["files"]))

	in.PathPattern = "*.html"
	assert.Equal(t, []any{indexName}, pathsOf(t, contentCallOK(t, c, admin(), in)["files"]))
	empty := contentCallOK(t, c, admin(), portalkit.SiteContentInput{Action: actionGetContent, Target: treeTarget + "/none/"})
	assert.Equal(t, []any{}, empty["files"])

	in.PathPattern = "["
	assert.Contains(t, contentRefusal(t, c, admin(), in), "path_pattern")
	assert.Contains(t, contentRefusal(t, c, admin(), portalkit.SiteContentInput{Action: actionGetContent, Target: treeTarget, Section: "Intro"}), "one file")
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
	in := portalkit.SiteContentInput{Action: actionGetContent, Target: treeTarget + "/d/"}
	for range 10 {
		got := contentCallOK(t, c, ctx, in)
		seen += len(pathsOf(t, got["files"]))
		if more, _ := got[textpatch.FieldTruncated].(bool); !more {
			break
		}
		next, _ := got["next_offset"].(float64)
		version, _ := got[fieldVersion].(float64)
		in.Offset, in.Version = int(next), int(version)
		assert.Contains(t, got[fieldMessage], fmt.Sprintf("offset %d and version %d", in.Offset, in.Version))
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
func changedLayout(t *testing.T) (*fixture, *Content) {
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
	in := portalkit.SiteContentInput{Action: actionDiff, Target: homeTarget, Rendered: true}
	got := contentCallOK(t, c, admin(), in)
	assert.EqualValues(t, 3, got["from_version"])
	assert.EqualValues(t, 4, got["to_version"])
	assert.Equal(t, "different", got["change"])
	assert.Contains(t, got[textpatch.FieldDiff], "-    <footer>Open daily</footer>\n+    <footer>Open weekly</footer>")
	assert.Equal(t, false, got[textpatch.FieldTruncated])
	in.FromVersion, in.ToVersion = 2, 3
	assert.Equal(t, "whitespace", contentCallOK(t, c, admin(), in)["change"])

	image := portalkit.SiteContentInput{Action: actionDiff, Target: treeTarget + "/logo.bin", Rendered: true, FromVersion: 1, ToVersion: 2}
	assert.Contains(t, contentCallOK(t, c, admin(), image)[fieldMessage], "Not a text file")
	in.Target = treeTarget
	assert.Contains(t, contentRefusal(t, c, admin(), in), "manage_site compare")
	in.Target = homeTarget
	assert.NotContains(t, contentRefusal(t, c, ctxAs("other@example.com", false, ""), in), "Open")
}
