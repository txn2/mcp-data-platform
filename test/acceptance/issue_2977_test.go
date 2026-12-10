//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2977: a for_each page's front matter is rendered for each
// output before the layout reads it. The ticket's example serves /widget/
// titled "Widget | Example" with page.permalink rendered to /widget/; a front
// matter value that does not render fails the publish naming the page and the
// key; an output still holding Liquid markup is listed in the build report.
//
// Wire forms: manage_site publish takes command, site and note as strings and
// files as a JSON array of objects of path and content strings; promote takes
// command, site, from and to as strings.

func source2977(productsPage string, widget string) []map[string]any {
	return []map[string]any{
		{"path": "_layouts/base.html", "content": `<html><head><title>{{ page.meta_title }}</title><link rel="canonical" href="{{ page.permalink }}"></head><body>{{ content }}</body></html>`},
		{"path": "_data/products/widget.json", "content": widget},
		{"path": "products.html", "content": productsPage},
		{"path": "index.html", "content": "---\nlayout: base\nmeta_title: Home\n---\n<h1>Home</h1>"},
	}
}

const products2977 = "---\nlayout: base\nfor_each: products\npermalink: /{{ item.slug }}/\nmeta_title: \"{{ item.name }} | Example\"\n---\n<h2>{{ item.name }}</h2><p>{{ item.blurb }}</p>"

func TestIssue2977_TheFrontMatterIsRenderedForEachOutput(t *testing.T) {
	c := connect(t)
	s := newSite2518(t, c)
	c.call("manage_site", map[string]any{
		"command": "publish", "site": s.name, "note": "products",
		"files": source2977(products2977, `{"name":"Widget","blurb":"A widget."}`),
	})
	s.promote2592(t)
	body := s.serves2592(t, "/widget/", "<h2>Widget</h2>").body
	if !strings.Contains(body, "<title>Widget | Example</title>") {
		t.Errorf("the title is not rendered: %s", body)
	}
	if !strings.Contains(body, `<link rel="canonical" href="/widget/">`) {
		t.Errorf("page.permalink is not the rendered address: %s", body)
	}
}

func TestIssue2977_AFrontMatterValueThatDoesNotRenderFailsThePublish(t *testing.T) {
	c := connect(t)
	s := newSite2518(t, c)
	broken := strings.Replace(products2977, `meta_title: "{{ item.name }} | Example"`, `meta_title: "{% if item.name %}{{ item.name }}"`, 1)
	res, text, err := c.callRaw("manage_site", map[string]any{
		"command": "publish", "site": s.name, "note": "broken",
		"files": source2977(broken, `{"name":"Widget"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(text, "products.html") || !strings.Contains(text, "meta_title") {
		t.Errorf("a front matter value that does not render: %s", text)
	}
}

func TestIssue2977_AnOutputStillHoldingMarkupIsReported(t *testing.T) {
	c := connect(t)
	s := newSite2518(t, c)
	out := c.call("manage_site", map[string]any{
		"command": "publish", "site": s.name, "note": "markup in a record",
		"files": source2977(products2977, `{"name":"Widget","blurb":"Price: {{ price }}"}`),
	})
	warned := false
	for _, w := range listOf(out, "warnings") {
		if asString(w["file"]) == "products.html" && strings.Contains(asString(w["message"]), "Liquid markup") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("the build report does not list the output: %v", out["warnings"])
	}
}
