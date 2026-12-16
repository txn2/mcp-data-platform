package sitecontent

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// #3094: a publish's dry run renders the release with the environment's
// records through the path Prepare takes, and stores nothing.

func outputPaths(files []site.File) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

func TestPreviewRendersTheEnvironmentsRecordsAndStoresNothing(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	st := &site.Site{ID: "s1", Name: "news"}
	got, err := w.r.Preview(ctx, st, "prod", w.trees)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, []string{"index.html", "posts/a/index.html", "posts/b/index.html"}, got.Pages, "the posts' pages and the home page that lists them")
	assert.Equal(t, []string{"index.html", "post.html"}, got.Templates)
	assert.Equal(t, []string{"posts"}, got.Collections)
	assert.Subset(t, outputPaths(got.Files), []string{"about.html", "style.css", "posts/a/index.html"})
	assert.Nil(t, got.Served, "the environment serves no content render yet")
	assert.Empty(t, w.puts, "nothing is stored")
	assert.Empty(t, w.renders, "no render is saved")

	w.pass()
	served := w.env.RenderID
	w.puts = nil
	delete(w.folder, "posts/b.json")
	got, err = w.r.Preview(ctx, st, "prod", w.trees)
	require.NoError(t, err)
	assert.Equal(t, []string{"index.html", "posts/a/index.html"}, got.Pages)
	assert.Contains(t, got.WasContent, "posts/b/index.html", "what the environment made from content now")
	assert.Contains(t, outputPaths(got.Served), "posts/b/index.html")
	assert.NotContains(t, outputPaths(got.Files), "posts/b/index.html", "a page whose record is gone is no longer made")
	assert.Empty(t, w.puts)
	assert.Len(t, w.renders, 1)
	assert.Equal(t, served, w.env.RenderID)
}

// A dry run's new source files are read from memory: it stored none of them.
func TestPreviewReadsTheUnstoredSource(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	body := "---\nlayout: base\nfor_each: posts\npermalink: /posts/{{ item.slug }}/\n---\n<h2>{{ item.title }}</h2>"
	trees := w.trees
	trees.Source = append([]site.File{}, trees.Source...)
	for i, f := range trees.Source {
		if f.Path == "post.html" {
			trees.Source[i] = fileOf("post.html", body)
		}
	}
	_, err := w.r.Preview(ctx, &site.Site{ID: "s1"}, "prod", trees)
	require.ErrorContains(t, err, "no such object", "a file never stored cannot be read from storage")

	trees.Unstored = []sitesvc.InputFile{{Path: "post.html", Body: []byte(body)}}
	got, err := w.r.Preview(ctx, &site.Site{ID: "s1"}, "prod", trees)
	require.NoError(t, err)
	assert.Contains(t, got.Pages, "posts/a/index.html")
	assert.Empty(t, w.puts)
}

func TestPreviewOfNothingToRender(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	st := &site.Site{ID: "s1"}
	w.mounts[0].Content = false
	got, err := w.r.Preview(ctx, st, "prod", w.trees)
	require.NoError(t, err)
	assert.Nil(t, got, "folders that hold no content")

	w = newWorld(t)
	w.trees = sitesvc.ReleaseTrees{Source: []site.File{fileOf("style.css", "body{}")}, Output: []site.File{fileOf("style.css", "body{}")}}
	got, err = w.r.Preview(ctx, st, "prod", w.trees)
	require.NoError(t, err)
	assert.Nil(t, got, "a release with no templates")

	w = newWorld(t)
	w.down = errors.New("database down")
	_, err = w.r.Preview(ctx, st, "prod", w.trees)
	require.ErrorContains(t, err, "database down")
}

// A release that does not render with the records is refused, as Prepare
// refuses it, naming the record.
func TestPreviewRefusesWhatPrepareRefuses(t *testing.T) {
	w := newWorld(t)
	files := map[string]string{}
	maps.Copy(files, site1)
	files["post.html"] = "---\nfor_each: posts\npermalink: /posts/{{ item.slug }}/\n---\n{{ 4 | divided_by: item.weight }}"
	w.publish(files)
	_, err := w.r.Preview(context.Background(), &site.Site{ID: "s1"}, "prod", w.trees)
	require.ErrorContains(t, err, "posts/a.json")
	require.ErrorContains(t, err, "does not render with the content of prod")
	_, refusedErr := errors.AsType[*sitesvc.RefusedError](err)
	assert.True(t, refusedErr, "refused, as a publish is")
	_, ok := errors.AsType[*siterender.RenderError](err)
	assert.True(t, ok, "naming the renderer's failures")
	assert.Empty(t, w.renders)
}

func TestContentOutputsOfNoIndex(t *testing.T) {
	pages, templates := contentOutputs(nil, map[string]bool{"posts": true})
	assert.Equal(t, []string{}, pages)
	assert.Equal(t, []string{}, templates)
}

// A dry render lists what it would store, cleaned and typed as a stored file
// is, and refuses a name that is not a path.
func TestADryWriterMeasures(t *testing.T) {
	w := newWorld(t)
	j := newJob(w.r, "s1", w.trees, &current{}, &folder{})
	j.dry = true
	wr := newWriter(context.Background(), j, "", nil)
	require.NoError(t, wr.Put("new/index.html", []byte("<p>new</p>")))
	require.Len(t, wr.files, 1)
	assert.Equal(t, fileOf("new/index.html", "<p>new</p>").SHA256, wr.files[0].SHA256)
	assert.Equal(t, site.ServedType("new/index.html"), wr.files[0].ContentType)
	require.Error(t, wr.Put("../escape.html", []byte("x")))
	assert.Empty(t, w.puts)
}
