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
		{"a.html", edit("one", "1")}, {"css/b.css", edit("two", "2")}, {"_redirects", edit("/b", "/c")},
	}})
	require.NoError(t, err)
	require.Len(t, res.Changes, 3)
	assert.Equal(t, "2", res.Changes[1].Result.Body)

	_, err = Apply(context.Background(), tree, Request{Named: []FileEdits{{"a.html", edit("no", "1")}, {"gone", edit("a", "b")}}})
	assert.ErrorContains(t, err, "a.html")
	assert.ErrorContains(t, err, "gone")

	for _, named := range [][]FileEdits{
		{{"../up", edit("a", "b")}},
		{{"a.html", nil}},
		{{"css/b.css", edit("two", "2")}, {"css/b.css", edit("two", "2")}},
	} {
		_, err = Apply(context.Background(), tree, Request{Named: named})
		assert.Equal(t, textpatch.CodeBadEdit, code(t, err))
	}
	_, err = Apply(context.Background(), tree, Request{Folder: "css/", Named: []FileEdits{{"a.html", edit("one", "1")}}})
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
