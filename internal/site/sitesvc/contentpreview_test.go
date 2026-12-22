package sitesvc

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
)

// #3094: a dry run of a site with content folders reports the pages the
// environment's content will render, through the content renderer's preview,
// and lists none of them as removed.

const postTemplate = "---\nfor_each: posts\npermalink: /blog/{{ item.slug }}/\n---\n<h1>{{ item.title }}</h1>"

// staticBlog publishes release 1 of a blog whose posts are static pages, with
// a content folder mounted.
func staticBlog(t *testing.T) (*Service, *fakeContent, map[string]site.File) {
	t.Helper()
	svc, store, _, _ := fixture(t)
	content := &fakeContent{}
	svc.Content = content
	store.sites[siteID].Media = []site.Mount{{Prefix: "/content/", Content: true}}
	_, err := svc.Publish(context.Background(), owner, publishReq(page("about.html"), page("blog/a/index.html"), page("blog/b/index.html")))
	require.NoError(t, err)
	served, err := store.Files(context.Background(), store.releases[siteID][0].ID)
	require.NoError(t, err)
	return svc, content, sitetree.Index(served)
}

func toPost(svc *Service) (*Published, error) {
	return svc.Publish(context.Background(), owner, PublishRequest{
		Site: "marketing", Base: 1, DryRun: true, Remove: []string{"blog/a/index.html", "blog/b/index.html"},
		Files: []InputFile{{Path: "post.html", Body: []byte(postTemplate)}},
	})
}

func rendered(path string) site.File {
	return site.File{Path: path, SHA256: "from-records-" + path, ContentType: "text/html; charset=utf-8", Size: 9}
}

func TestDryRun_ContentPagesAreNeverRemoved(t *testing.T) {
	svc, content, served := staticBlog(t)
	content.preview = &sitetree.ContentPreview{
		Files:       []site.File{served["about.html"], rendered("blog/a/index.html"), rendered("blog/b/index.html")},
		Pages:       []string{"blog/a/index.html", "blog/b/index.html"},
		Collections: []string{"posts"}, Templates: []string{"post.html"},
	}
	pub, err := toPost(svc)
	require.NoError(t, err)
	assert.Equal(t, []string{site.EnvDev}, content.previewed, "the target environment's records")
	require.NotNil(t, pub.Outputs.FromContent)
	assert.Equal(t, []string{"blog/a/index.html", "blog/b/index.html"}, pub.Outputs.FromContent.Pages)
	assert.Equal(t, 2, pub.Outputs.FromContent.Total)
	assert.Equal(t, site.EnvDev, pub.Outputs.FromContent.Environment)
	assert.Equal(t, []string{"posts"}, pub.Outputs.FromContent.Collections)
	assert.Equal(t, []string{"post.html"}, pub.Outputs.FromContent.Templates)
	assert.Empty(t, pub.Outputs.Removed, "the publish serves them")
	assert.Empty(t, pub.Outputs.Changed, "content pages are listed apart")
	assert.Empty(t, pub.Outputs.FromContent.Removed)
	assert.Zero(t, pub.OutputsChanged)

	trees := content.previewTrees[0]
	require.Len(t, trees.Unstored, 1)
	assert.Equal(t, postTemplate, string(trees.Unstored[0].Body), "the new file is read from memory, never stored")
	assert.Contains(t, paths(trees.Source), "post.html")
	assert.NotContains(t, paths(trees.Source), "blog/a/index.html")
	assert.Empty(t, content.prepared[1:], "a dry run prepares no render")
}

// A page the environment made from content whose record is gone is removed,
// and named as made from content; a page of the release's own that is gone is
// removed and counted.
func TestDryRun_APageWhoseRecordIsGoneIsRemoved(t *testing.T) {
	svc, content, served := staticBlog(t)
	content.preview = &sitetree.ContentPreview{
		Served: []site.File{
			served["about.html"], served["blog/b/index.html"], rendered("blog/a/index.html"), rendered("blog/old/index.html"), rendered("contact.html"),
		},
		WasContent:  []string{"blog/a/index.html", "blog/old/index.html"},
		Files:       []site.File{served["about.html"], rendered("blog/a/index.html")},
		Pages:       []string{"blog/a/index.html"},
		Collections: []string{"posts"}, Templates: []string{"post.html"},
	}
	pub, err := toPost(svc)
	require.NoError(t, err)
	assert.Equal(t, []string{"blog/b/index.html", "blog/old/index.html", "contact.html"}, pub.Outputs.Removed)
	assert.Equal(t, []string{"blog/old/index.html"}, pub.Outputs.FromContent.Removed)
	assert.Equal(t, []string{"blog/a/index.html"}, pub.Outputs.FromContent.Pages)
	assert.Equal(t, 2, pub.OutputsChanged, "the release's own pages, not the content pages")
}

// A site with no content folders answers as it did, with no from_content.
func TestDryRun_ASiteWithoutContentIsUnchanged(t *testing.T) {
	svc, store, _, _ := fixture(t)
	content := &fakeContent{}
	svc.Content = content
	_, err := svc.Publish(context.Background(), owner, publishReq(page("about.html"), page("blog/a/index.html")))
	require.NoError(t, err)
	pub, err := svc.Publish(context.Background(), owner, PublishRequest{Site: "marketing", Base: 1, DryRun: true, Remove: []string{"blog/a/index.html"}})
	require.NoError(t, err)
	assert.Empty(t, content.previewed)
	assert.Equal(t, 1, pub.OutputsChanged)
	assert.Equal(t, []string{"blog/a/index.html"}, pub.Outputs.Removed)
	raw, err := json.Marshal(pub)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "from_content")

	store.sites[siteID].Media = []site.Mount{{Prefix: "/content/", Content: true}}
	pub, err = svc.Publish(context.Background(), owner, PublishRequest{Site: "marketing", Base: 1, DryRun: true, Remove: []string{"blog/a/index.html"}})
	require.NoError(t, err)
	assert.Equal(t, []string{site.EnvDev}, content.previewed)
	assert.Nil(t, pub.Outputs.FromContent, "folders that hold no content render nothing")
	assert.Equal(t, []string{"blog/a/index.html"}, pub.Outputs.Removed)
}

// What the renderer refuses, the dry run answers as it is.
func TestDryRun_AnswersTheRenderersRefusal(t *testing.T) {
	svc, content, _ := staticBlog(t)
	content.err = &RefusedError{Msg: "the release does not render with the content of dev: posts/a.json: bad"}
	_, err := toPost(svc)
	var refusedErr *RefusedError
	require.ErrorAs(t, err, &refusedErr)
	assert.Contains(t, err.Error(), "posts/a.json")
}
