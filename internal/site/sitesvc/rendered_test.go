package sitesvc

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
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

	found, err := svc.LocateTree(ctx, owner, renderedAt(""), textpatch.LocateQuery{Find: "Anvil"}, sitetree.Page{Offset: 0, Release: 0})
	require.NoError(t, err)
	assert.Equal(t, 1, found.Count)

	list, err = svc.Tree(ctx, owner, refAt(""), 0, 0)
	require.NoError(t, err)
	assert.Contains(t, paths(list.Files), layoutPath, "without it the source is read, as before")

	_, err = svc.ReadFile(ctx, viewer, renderedAt("p/a/index.html"))
	require.ErrorIs(t, err, site.ErrNotAllowed, "no one gains access by asking for the rendered files")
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
	require.ErrorContains(t, patch(renderedAt("p/a/index.html")), "mcp:site:marketing/dev/product.html")
	require.ErrorContains(t, patch(refAt("p/a/index.html")), "mcp:site:marketing/dev/product.html", "with or without rendered")
	require.ErrorContains(t, patch(renderedAt("logo.png")), "mcp:site:marketing/dev/logo.png", "a file served as it is")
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
