package sitepatch

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

func treeOf(files map[string]string) Tree {
	t := Tree{
		Clean: func(n string) (string, error) {
			if n == "../up" {
				return "", errors.New("leaves the site")
			}
			return n, nil
		},
		Text: func(_ context.Context, n string) (string, string, error) {
			body, ok := files[n]
			if !ok {
				return "", "", errors.New("no such file")
			}
			return body, "text/html", nil
		},
	}
	for n, body := range files {
		ct := "text/html"
		if n == "logo.png" {
			ct = "image/png"
		}
		t.Files = append(t.Files, site.File{Path: n, ContentType: ct, Size: int64(len(body))})
	}
	return t
}

func edit(find, replace string) []textpatch.Edit {
	return []textpatch.Edit{{Find: find, Replace: replace}}
}

func code(t *testing.T, err error) string {
	t.Helper()
	var e *textpatch.Error
	require.ErrorAs(t, err, &e)
	return e.Code
}

func TestApplyAcrossAFolder(t *testing.T) {
	tree := treeOf(map[string]string{
		"a.html": "<head></head>", "b/c.html": "<head></head>x", "d.html": "none", "logo.png": "<head>", "_redirects": "<head>",
	})
	res, err := Apply(context.Background(), tree, Request{Edits: edit("</head>", "<meta></head>")})
	require.NoError(t, err)
	require.Len(t, res.Changes, 2)
	assert.Contains(t, res.Changes[0].Result.Body, "<meta></head>")
	assert.Equal(t, 1, res.Unmatched)
	assert.Equal(t, 1, res.NotRead)

	// An edit only some files match is made in those.
	two := append(edit("</head>", "<meta></head>"), textpatch.Edit{Find: "none", Replace: "some"})
	res, err = Apply(context.Background(), tree, Request{Edits: two})
	require.NoError(t, err)
	assert.Len(t, res.Changes, 3)

	_, err = Apply(context.Background(), tree, Request{Edits: append(two, textpatch.Edit{Find: "nowhere", Replace: ""})})
	assert.Equal(t, textpatch.CodeNoMatch, code(t, err))
	assert.ErrorContains(t, err, "edit 2")
	_, err = Apply(context.Background(), tree, Request{Edits: two, PathPattern: "*.md"})
	assert.ErrorContains(t, err, "no text file")
	for _, bad := range []Request{{}, {Edits: two, PathPattern: "[a"}, {Edits: two, Named: []FileEdits{{Path: "a.html", Edits: two}}}} {
		_, err = Apply(context.Background(), tree, bad)
		assert.Equal(t, textpatch.CodeBadEdit, code(t, err))
	}
}

func TestApplyNamesEveryFileThatFailed(t *testing.T) {
	files := map[string]string{"ok.html": "x"}
	for i := range 30 {
		files[fmt.Sprintf("p%02d.html", i)] = "x x"
	}
	_, err := Apply(context.Background(), treeOf(files), Request{Edits: edit("x", "y")})
	assert.Equal(t, textpatch.CodeAmbiguous, code(t, err))
	for i := range 30 {
		assert.ErrorContains(t, err, fmt.Sprintf("p%02d.html", i))
	}
	assert.NotContains(t, err.Error(), "ok.html")
}

func TestApplyToNamedFiles(t *testing.T) {
	tree := treeOf(map[string]string{"a.html": "one", "css/b.css": "two", "_redirects": "/a /b"})
	res, err := Apply(context.Background(), tree, Request{Named: []FileEdits{
		{Path: "a.html", Edits: edit("one", "1")}, {Path: "css/b.css", Edits: edit("two", "2")}, {Path: "_redirects", Edits: edit("/b", "/c")},
	}})
	require.NoError(t, err)
	require.Len(t, res.Changes, 3)
	assert.Equal(t, "2", res.Changes[1].Result.Body)

	_, err = Apply(context.Background(), tree, Request{Named: []FileEdits{{Path: "a.html", Edits: edit("no", "1")}, {Path: "gone", Edits: edit("a", "b")}}})
	assert.ErrorContains(t, err, "a.html")
	assert.ErrorContains(t, err, "gone")

	for _, named := range [][]FileEdits{
		{{Path: "../up", Edits: edit("a", "b")}},
		{{Path: "a.html", Edits: nil}},
		{{Path: "css/b.css", Edits: edit("two", "2")}, {Path: "css/b.css", Edits: edit("two", "2")}},
	} {
		_, err = Apply(context.Background(), tree, Request{Named: named})
		assert.Equal(t, textpatch.CodeBadEdit, code(t, err))
	}
	_, err = Apply(context.Background(), tree, Request{Folder: "css/", Named: []FileEdits{{Path: "a.html", Edits: edit("one", "1")}}})
	assert.ErrorContains(t, err, "outside")
}

func TestApplyBounds(t *testing.T) {
	files := map[string]string{}
	for i := range MaxFiles + 1 {
		files[fmt.Sprint(i)] = "x"
	}
	_, err := Apply(context.Background(), treeOf(files), Request{Edits: edit("x", "y")})
	assert.ErrorContains(t, err, "at most")
	tree := treeOf(map[string]string{"a.html": "x"})
	tree.Text = func(context.Context, string) (string, string, error) { return "", "", errors.New("storage down") }
	_, err = Apply(context.Background(), tree, Request{Edits: edit("x", "y")})
	assert.ErrorContains(t, err, "storage down")
}

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		pattern, name string
		want          bool
	}{
		{"", "a/b", true},
		{"*.html", "deep/er/a.html", true},
		{"*.html", "a.css", false},
		{"blog/**/*.md", "blog/a.md", true},
		{"blog/**/*.md", "blog/x/y/a.md", true},
		{"blog/**/*.md", "other/a.md", false},
		{"/blog/*.md", "blog/a.md", true},
		{"blog/*.md", "blog/x/a.md", false},
		{"blog/**", "blog/x/a.md", true},
		{"**/**/**/**/z", "a/b/c/d/e/f", false},
	} {
		assert.Equal(t, c.want, Matches(c.pattern, c.name), "%s %s", c.pattern, c.name)
	}
}

// TestApplyCreatesANamedFile holds #2978: a named entry with create adds a
// file in the same change as the edits, and a create of a path the site holds
// is refused, writing nothing.
func TestApplyCreatesANamedFile(t *testing.T) {
	tree := treeOf(map[string]string{"a.html": "<body></body>", "b.html": "<body></body>"})
	inc := `{% include "banner.html" %}<body>`
	res, err := Apply(context.Background(), tree, Request{Named: []FileEdits{
		{Path: "_includes/banner.html", Create: true, Content: "<div>Sale</div>\n"},
		{Path: "a.html", Edits: edit("<body>", inc)},
		{Path: "b.html", Edits: edit("<body>", inc)},
	}})
	require.NoError(t, err)
	require.Len(t, res.Changes, 3)
	created := res.Changes[0]
	assert.True(t, created.Created)
	assert.Equal(t, "_includes/banner.html", created.Path)
	assert.Equal(t, "<div>Sale</div>\n", created.Result.Body)
	assert.Contains(t, created.Result.Diff, "+<div>Sale</div>")
	assert.Contains(t, created.ContentType, "text/html")
	assert.False(t, res.Changes[1].Created)

	for name, entry := range map[string]FileEdits{
		"exists":            {Path: "a.html", Create: true, Content: "x"},
		"create and edits":  {Path: "new.html", Create: true, Content: "x", Edits: edit("a", "b")},
		"content no create": {Path: "a.html", Content: "x"},
		"too big":           {Path: "big.html", Create: true, Content: "0123456789"},
	} {
		_, err := Apply(context.Background(), tree, Request{MaxBytes: 5, Named: []FileEdits{entry}})
		assert.Equal(t, textpatch.CodeBadEdit, code(t, err), name)
	}
}
