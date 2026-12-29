package sitesvc

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

func renderedAt(path string) site.Ref {
	ref := refAt(path)
	ref.Rendered = true
	return ref
}

// TestContent_RenderedReadsWhatIsServed: whoever reads a site's source may read
// what it renders, and no one else gains it (#2920).
func TestContent_RenderedReadsWhatIsServed(t *testing.T) {
	ctx := context.Background()
	svc, store, _ := seededRender(t)

	page, err := svc.ReadFile(ctx, owner, renderedAt("p/a/index.html"))
	require.NoError(t, err)
	assert.Contains(t, page.Body, "Anvil")
	assert.NotContains(t, page.Body, "{{")

	list, err := svc.Tree(ctx, owner, renderedAt(""), 0, 0)
	require.NoError(t, err)
	names := paths(list.Files)
	assert.Contains(t, names, "p/a/index.html")
	assert.NotContains(t, names, layoutPath)

	found, err := svc.LocateTree(ctx, owner, renderedAt(""), textpatch.LocateQuery{Find: "Anvil"}, sitepatch.Page{Offset: 0, Release: 0})
	require.NoError(t, err)
	assert.Equal(t, 1, found.Count)

	list, err = svc.Tree(ctx, owner, refAt(""), 0, 0)
	require.NoError(t, err)
	assert.Contains(t, paths(list.Files), layoutPath, "without it the source is read, as before")

	_, err = svc.ReadFile(ctx, viewer, renderedAt("p/a/index.html"))
	require.ErrorIs(t, err, site.ErrNotFound, "no one gains access by asking for the rendered files")
	grant(store, viewer.Email, site.LevelView)
	page, err = svc.ReadFile(ctx, viewer, renderedAt("p/a/index.html"))
	require.NoError(t, err)
	assert.Contains(t, page.Body, "Anvil")
}

// An edit of a rendered file is refused, naming the source to edit.
func TestPatch_RenderedIsRefusedNamingItsSource(t *testing.T) {
	ctx := context.Background()
	svc, store, _ := seededRender(t)
	patch := func(ref site.Ref) error {
		_, err := svc.PatchFile(ctx, owner, PatchRequest{Ref: ref, Edits: edit("Anvil", "Hammer")})
		return err
	}
	require.ErrorContains(t, patch(renderedAt("p/a/index.html")), "edit its source, product.html")
	require.ErrorContains(t, patch(refAt("p/a/index.html")), "edit its source, product.html", "with or without rendered")
	require.ErrorContains(t, patch(renderedAt("logo.png")), "edit its source, logo.png", "a file served as it is")
	require.ErrorContains(t, patch(renderedAt("nothing.html")), "edit the source it is rendered from")
	require.ErrorContains(t, patch(refAt("nothing.html")), "has no file")
	assert.Len(t, store.releases[siteID], 1)
}

// A dry run lists the rendered files the edit changes.
func TestDryRun_ListsTheOutputsItChanges(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := seededRender(t)
	pub, err := svc.Publish(ctx, owner, PublishRequest{
		Site: "marketing", Base: 1, DryRun: true, Remove: []string{"_data/products/z.json"},
		Files: []InputFile{
			{Path: recordPath, Body: []byte(`{"name":"Hammer"}`)},
			{Path: "_data/products/n.json", Body: []byte(`{"name":"New"}`)},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 3, pub.OutputsChanged)
	assert.Equal(t, &sitetree.Outputs{Added: []string{"p/n/index.html"}, Changed: []string{"p/a/index.html"}, Removed: []string{"p/z/index.html"}}, pub.Outputs)
}

// A rendered read of an environment that serves its release rendered with
// content reads those pages, the content pages included, not the release's
// own output (#3024).
func TestContent_RenderedReadsTheContentRenderServed(t *testing.T) {
	ctx := context.Background()
	svc, store, objects := seededRender(t)
	rel := store.releases[siteID][0]
	served := site.File{Path: "blog/index.html", SHA256: "abc", ContentType: "text/html", Size: 22, StoredIn: "render:r1"}
	require.NoError(t, objects.PutObject(ctx, svc.Bucket, ObjectKey(siteID, served, ""), []byte("<li>Launch day</li>"), "text/html"))

	page, err := svc.ReadFile(ctx, owner, renderedAt("p/a/index.html"))
	require.NoError(t, err, "with no content renderer the release's own output is read")
	assert.Contains(t, page.Body, "Anvil")

	svc.Content = &fakeContent{}
	_, err = svc.ReadFile(ctx, owner, renderedAt("blog/index.html"))
	require.Error(t, err, "an environment serving no content render reads the release's output")

	store.served = map[string][]site.File{fmt.Sprintf("%s/%s/%d", siteID, site.EnvDev, rel.Number): {served}}
	page, err = svc.ReadFile(ctx, owner, renderedAt("blog/index.html"))
	require.NoError(t, err)
	assert.Contains(t, page.Body, "Launch day", "the page the environment serves, from its records")
	list, err := svc.Tree(ctx, owner, renderedAt(""), 0, 0)
	require.NoError(t, err)
	assert.Contains(t, paths(list.Files), "blog/index.html")
	found, err := svc.LocateTree(ctx, owner, renderedAt(""), textpatch.LocateQuery{Find: "Launch"}, sitepatch.Page{})
	require.NoError(t, err)
	assert.Equal(t, 1, found.Count)

	list, err = svc.Tree(ctx, owner, refAt(""), 0, 0)
	require.NoError(t, err)
	assert.NotContains(t, paths(list.Files), "blog/index.html", "the source is read as before")

	_, err = svc.ReadFile(ctx, viewer, renderedAt("blog/index.html"))
	require.ErrorIs(t, err, site.ErrNotFound, "no one gains a page they could not open")

	store.failServed = errors.New("down")
	_, err = svc.ReadFile(ctx, owner, renderedAt("blog/index.html"))
	require.ErrorContains(t, err, "down")
}
