package siterender

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestForEachFrontMatterIsRendered holds #2977: each output of a for_each page
// renders its front matter with its own item before a layout reads page, and
// page.permalink is the address it is served at.
func TestForEachFrontMatterIsRendered(t *testing.T) {
	c, idx := renderTree(t, map[string]string{
		"_layouts/base.html":         `<title>{{ page.meta_title }}</title><link rel="canonical" href="{{ page.permalink }}">{{ content }}`,
		"_data/products/widget.json": `{"name":"Widget"}`,
		"products.html":              "---\nlayout: base\nfor_each: products\npermalink: /{{ item.slug }}/\nmeta_title: \"{{ item.name }} | Example\"\ncount: 3\n---\n{{ item.name }}",
	})
	got := c.files["widget/index.html"]
	assert.Contains(t, got, "<title>Widget | Example</title>")
	assert.Contains(t, got, `href="/widget/"`)
	assert.Empty(t, idx.Warnings, "a rendered page leaves no markup behind")
}

// TestForEachFrontMatterLiquidErrorFailsThePublish names the page and key.
func TestForEachFrontMatterLiquidErrorFailsThePublish(t *testing.T) {
	_, err := Render(context.Background(), tree(map[string]string{
		"_data/products/widget.json": `{"name":"Widget"}`,
		"products.html":              "---\nfor_each: products\npermalink: /{{ item.slug }}/\nmeta_title: \"{{ item.name | nosuchfilter }}\"\n---\nx",
	}), Options{}, newCapture())
	var re *RenderError
	require.True(t, errors.As(err, &re), "%v", err)
	assert.Contains(t, err.Error(), "products.html")
	assert.Contains(t, err.Error(), "meta_title")
}

// TestUnrenderedMarkupIsReported lists an output still holding Liquid.
func TestUnrenderedMarkupIsReported(t *testing.T) {
	_, idx := renderTree(t, map[string]string{
		"_data/products/widget.json": `{"name":"{{ not rendered }}"}`,
		"products.html":              "---\nfor_each: products\npermalink: /{{ item.slug }}/\n---\n{{ item.name }}",
		"raw.html":                   "---\n---\n{% raw %}{{ shown }}{% endraw %}",
	})
	require.Len(t, idx.Warnings, 1)
	assert.Equal(t, "products.html", idx.Warnings[0].File)
	assert.True(t, strings.Contains(idx.Warnings[0].Message, "widget/index.html"), idx.Warnings[0].Message)
}
