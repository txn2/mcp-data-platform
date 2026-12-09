package siterender

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func contentSite() map[string]string {
	return map[string]string{
		"_layouts/post.html": `<html><head><title>{{ item.title }}</title></head><body>{{ item.body }}<a href="{{ item.link }}">{{ item.title | escape }}</a><script>var t = "{{ item.title }}";</script></body></html>`,
		"post.html":          "---\nfor_each: posts\npermalink: /{{ item.slug }}.html\nlayout: post\n---\n",
		"index.html":         "---\ntitle: Home\n---\n{% for p in site.data.posts %}<li>{{ p.title }}</li>{% endfor %}",
		"about.html":         "<p>about</p>",
	}
}

func renderContent(t *testing.T, files map[string]string, c *Content) (*capture, error) {
	t.Helper()
	out := newCapture()
	_, err := Render(context.Background(), tree(files), Options{Content: c}, out)
	return out, err
}

var posts = &Content{Collections: map[string]bool{"posts": true}}

func TestContentNeverBecomesCode(t *testing.T) {
	files := contentSite()
	files["_data/posts/a.json"] = `{"title":"\"</title><script>alert(1)</script>","link":"javascript:alert(1)","body":"<p onclick=x>Hi</p><script>alert(2)</script>"}`
	out, err := renderContent(t, files, posts)
	require.NoError(t, err)
	page := out.files["a.html"]
	assert.NotContains(t, page, "alert(2)")
	assert.NotContains(t, page, "onclick")
	assert.NotContains(t, page, "javascript:")
	assert.NotContains(t, page, "<script>alert")
	assert.Contains(t, page, "<p>Hi</p>", "the HTML a record may hold is kept")
	assert.Contains(t, page, `<a href="#">`)
	assert.NotContains(t, out.files["index.html"], "<script")
}

// A page's own address, its record's file name and its collection's are the
// record's words too.
func TestContentIsEscapedInAddressesAndNames(t *testing.T) {
	const bad = `x' onclick='alert(1)`
	files := contentSite()
	files["_layouts/post.html"] = `<html><a href='{{ page.url }}'>{% for f in item %}<b title='{{ f[1] }}'></b>{% endfor %}</a></html>`
	files["index.html"] = "---\ntitle: Home\n---\n{% for c in site.data %}<i title='{{ c[0] }}'></i>{% endfor %}"
	files["_data/posts/"+bad+".json"] = `{"title":"x"}`
	files["_data/"+bad+"/a.json"] = `{"title":"x"}`
	out, err := renderContent(t, files, &Content{Collections: map[string]bool{"posts": true, bad: true}})
	require.NoError(t, err)
	for name, page := range out.files {
		assert.NotContains(t, page, "onclick='", name)
	}
	assert.Contains(t, out.files[bad+".html"], "onclick=&#39;", "it is there, as text")

	files = contentSite()
	files["_data/posts/a.json"] = `{"title":"x","slug":"a\"><b>"}`
	_, err = renderContent(t, files, posts)
	require.ErrorContains(t, err, "not one a page can have")
}

func TestContentIsEmptyWhenThereIsNone(t *testing.T) {
	out, err := renderContent(t, contentSite(), posts)
	require.NoError(t, err)
	assert.Contains(t, out.files, "index.html")
	_, err = Render(context.Background(), tree(contentSite()), Options{}, newCapture())
	require.Error(t, err, "a release's own collection must exist")
}

func TestARecordThatFailsIsNamed(t *testing.T) {
	for name, tc := range map[string]struct{ record, want string }{
		"json":     {"{\n\"title\": oops}", "invalid character"},
		"taken":    {`{"title":"x","slug":"about"}`, "already in use"},
		"underbar": {`{"title":"x","slug":"_x"}`, "not one a page can have"},
		"mounted":  {`{"title":"x","slug":"media/x"}`, "already in use"},
	} {
		t.Run(name, func(t *testing.T) {
			files := contentSite()
			files["_data/posts/good.json"] = `{"title":"Good"}`
			files["_data/posts/bad.json"] = tc.record
			c := &Content{Collections: posts.Collections, Taken: func(o string) bool { return o == "media/x.html" }}
			_, err := renderContent(t, files, c)
			failed, ok := errors.AsType[*RenderError](err)
			require.True(t, ok, "%v", err)
			require.Len(t, failed.Failures, 1, "%v", failed.Failures)
			assert.Equal(t, "_data/posts/bad.json", failed.Failures[0].Record)
			assert.Contains(t, failed.Failures[0].Message, tc.want)
			if name == "json" {
				assert.Equal(t, 2, failed.Failures[0].Line)
			}
		})
	}
}

// A record cannot name itself as another file, to blame that one.
func TestARecordCannotNameItsOwnFile(t *testing.T) {
	files := contentSite()
	files["_data/posts/bad.json"] = `{"title":"x","slug":"_x","file":"_data/posts/other.json"}`
	_, err := renderContent(t, files, posts)
	failed, ok := errors.AsType[*RenderError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, "_data/posts/bad.json", failed.Failures[0].Record)
}
