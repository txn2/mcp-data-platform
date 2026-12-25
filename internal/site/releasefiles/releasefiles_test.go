package releasefiles

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
)

var limits = siteconfig.Config{MaxFiles: 3, MaxFileBytes: 10, MaxReleaseBytes: 20}

func file(name, body string) Input { return Input{Path: name, Body: []byte(body)} }

// first is a release of two files, as a basis for the next one.
func first(t *testing.T) *Basis {
	t.Helper()
	b, err := Prepare(Request{Files: []Input{file("index.html", "one"), file("a.css", "a{}"), file(".DS_Store", "x")}}, NewBasis(nil, nil), limits)
	require.NoError(t, err)
	require.Len(t, b.Inputs, 2, "what a computer adds to a folder is left out")
	return NewBasis(&site.Release{Number: 1}, b.Source())
}

func paths(files []site.File) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

func TestPrepare_Overlay(t *testing.T) {
	base := first(t)
	b, err := Prepare(Request{Overlay: true, Files: []Input{file("index.html", "two"), file("_redirects", "/old / 301")}, Remove: []string{"a.css"}}, base, limits)
	require.NoError(t, err)
	assert.Equal(t, []string{"a.css"}, b.Removed)
	assert.Equal(t, []string{"index.html"}, paths(b.Source()))
	assert.Len(t, b.Data.Redirects, 1)
	assert.False(t, b.Unchanged(base))

	b, err = Prepare(Request{Overlay: true, Files: []Input{file("index.html", "one")}}, base, limits)
	require.NoError(t, err)
	assert.Empty(t, b.Inputs)
	assert.ElementsMatch(t, []string{"index.html", "a.css"}, paths(b.Kept))
	assert.True(t, b.Unchanged(base))
}

func TestPrepare_Refusals(t *testing.T) {
	base := first(t)
	for name, c := range map[string]struct {
		req  Request
		want string
	}{
		"nothing":            {Request{}, "no files"},
		"twice":              {Request{Files: []Input{file("a.html", "a"), file("a.html", "b")}}, "appears twice"},
		"one too large":      {Request{Files: []Input{file("a.html", strings.Repeat("a", 11))}}, "11 bytes"},
		"too large together": {Request{Files: []Input{file("a", strings.Repeat("a", 10)), file("b", strings.Repeat("b", 10)), file("c", "c")}}, "21 bytes"},
		"too many":           {Request{Files: []Input{file("a", "a"), file("b", "b"), file("c", "c"), file("d", "d")}}, "4 files"},
		"outside the site":   {Request{Files: []Input{file("../a", "a")}}, ".."},
		"bad redirects":      {Request{Files: []Input{file("_redirects", "/a")}}, "_redirects"},
		"deleted of nothing": {Request{Files: []Input{file("a", "a")}, Remove: []string{"b"}}, "from a base"},
		"deleted, not there": {Request{Overlay: true, Remove: []string{"b"}}, "no file"},
		"deleted and sent":   {Request{Overlay: true, Files: []Input{file("a.css", "b")}, Remove: []string{"a.css"}}, "both sent and deleted"},
		"deleted outside":    {Request{Overlay: true, Remove: []string{"../b"}}, ".."},
	} {
		_, err := Prepare(c.req, base, limits)
		refusal, ok := errors.AsType[*RefusedError](err)
		if assert.True(t, ok, "%s: %v", name, err) {
			assert.Contains(t, refusal.Error(), c.want, name)
			assert.NoError(t, refusal.Unwrap(), name)
		}
	}
}

func TestReusable(t *testing.T) {
	base := NewBasis(&site.Release{}, []site.File{
		{Path: "a.css", SHA256: "1", ContentType: "text/css"},
		{Path: "b.css", SHA256: "2", ContentType: "text/css", StoredIn: "releases/1"},
	})
	f, ok := base.Reusable(Input{Path: "c.css", Sum: "1"}, "text/css")
	assert.True(t, ok)
	assert.Equal(t, "c.css", f.Path)
	_, ok = base.Reusable(Input{Path: "b.css", Sum: "2"}, "text/css")
	assert.True(t, ok)
	_, ok = base.Reusable(Input{Path: "c.css", Sum: "2"}, "text/css")
	assert.False(t, ok, "it is stored at its own path")
	_, ok = base.Reusable(Input{Path: "a.html", Sum: "1"}, "text/html")
	assert.False(t, ok, "it is served as something else")
}

// bucket keeps what is stored, and fails for a key that ends in fail.
type bucket struct {
	kept map[string]int
	fail string
}

func (b *bucket) PutObject(_ context.Context, _, key string, body []byte, _ string) error {
	if b.fail != "" && strings.HasSuffix(key, b.fail) {
		return errors.New("the storage does not answer")
	}
	b.kept[key] = len(body)
	return nil
}

func TestPut(t *testing.T) {
	long := Input{Path: "index.html", Body: []byte(strings.Repeat("<p>Open until 20:00</p>", 200)), Sum: "abc"}
	b := &bucket{kept: map[string]int{}}
	f, err := Put(t.Context(), Place{Objects: b, Bucket: "sites", Site: "site_a"}, long)
	require.NoError(t, err)
	assert.Len(t, b.kept, 3)
	assert.Less(t, f.GzipSize, f.Size)
	assert.Positive(t, f.BrotliSize)

	b.kept = map[string]int{}
	f, err = Put(t.Context(), Place{Objects: b, Site: "site_a"}, Input{Path: "a.html", Body: []byte("short"), Sum: "abd"})
	require.NoError(t, err)
	assert.Len(t, b.kept, 1)
	assert.Zero(t, f.GzipSize)

	for _, part := range []string{"abc", "gz", "br"} {
		_, err = Put(t.Context(), Place{Objects: &bucket{kept: map[string]int{}, fail: part}, Site: "site_a"}, long)
		assert.ErrorContains(t, err, "does not answer", part)
	}
}

func TestTree(t *testing.T) {
	tree := Tree([]site.File{{Path: "a.css", Size: 3}, {Path: "new.html", Size: 3}}, []Input{file("new.html", "new")}, func(f site.File) ([]byte, error) {
		return []byte("stored " + f.Path), nil
	})
	got, err := fs.ReadFile(tree, "new.html")
	require.NoError(t, err)
	assert.Equal(t, "new", string(got))
	got, err = fs.ReadFile(tree, "a.css")
	require.NoError(t, err)
	assert.Equal(t, "stored a.css", string(got))
	_, err = fs.ReadFile(tree, "gone.html")
	assert.ErrorIs(t, err, fs.ErrNotExist)
}
