package siterender

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// TestACollectionNamedCategoriesWinsOverTheTaxonomy holds #3149: a for_each
// over categories makes a page per record of a collection of that name.
func TestACollectionNamedCategoriesWinsOverTheTaxonomy(t *testing.T) {
	c, idx := renderTree(t, map[string]string{
		"_layouts/base.html":             baseLayout,
		"_data/categories/soups.json":    `{"slug": "soups", "name": "Soups"}`,
		"_data/categories/salads.json":   `{"slug": "salads", "name": "Salads"}`,
		"_data/categories/desserts.json": `{"slug": "desserts", "name": "Desserts"}`,
		"category.html":                  "---\nfor_each: categories\npermalink: /categories/{{ item.slug }}/\n---\n{{ item.name }}",
		"index.html":                     "---\n---\n{% for c in site.data.categories %}{{ c.name }};{% endfor %}",
	})
	for _, slug := range []string{"soups", "salads", "desserts"} {
		if _, ok := c.files["categories/"+slug+"/index.html"]; !ok {
			t.Errorf("no page for %s: %v", slug, slices.Sorted(maps.Keys(c.files)))
		}
	}
	if got := c.files["categories/soups/index.html"]; got != "Soups" {
		t.Errorf("soups: %q", got)
	}
	if len(idx.Warnings) != 0 {
		t.Errorf("no page carries categories, so nothing clashes: %v", idx.Warnings)
	}
}

// TestAClashWithThePagesFieldIsWarned: pages that also carry categories are
// told the collection won, naming it.
func TestAClashWithThePagesFieldIsWarned(t *testing.T) {
	_, idx := renderTree(t, map[string]string{
		"_layouts/base.html":      baseLayout,
		"_data/categories/a.json": `{"slug": "a"}`,
		"post.html":               "---\ncategories: [News]\n---\np",
		"category.html":           "---\nfor_each: categories\npermalink: /c/{{ item.slug }}/\n---\nx",
	})
	if len(idx.Warnings) != 1 {
		t.Fatalf("warnings: %v", idx.Warnings)
	}
	w := idx.Warnings[0]
	if w.File != "category.html" || !strings.Contains(w.Message, "_data/categories") || !strings.Contains(w.Message, "wins over") {
		t.Errorf("warning: %+v", w)
	}
}

// TestWithNoCollectionTheTaxonomyStays: a site with no categories collection
// keeps making a page per value of its pages' field.
func TestWithNoCollectionTheTaxonomyStays(t *testing.T) {
	c, idx := renderTree(t, map[string]string{
		"_layouts/base.html": baseLayout,
		"a.html":             "---\ncategories: [Soups]\n---\na",
		"category.html":      "---\nfor_each: categories\npermalink: /c/{{ item.slug }}/\n---\n{{ item.name }}",
	})
	if got := c.files["c/soups/index.html"]; got != "Soups" {
		t.Errorf("taxonomy page: %q (%v)", got, slices.Sorted(maps.Keys(c.files)))
	}
	if len(idx.Warnings) != 0 {
		t.Errorf("warnings: %v", idx.Warnings)
	}
}

// TestAMountedCategoriesFolderMakesItsPages: a content folder named
// categories makes the category pages when content renders (#3149's example),
// and a publish checked without its records makes none and fails nothing.
func TestAMountedCategoriesFolderMakesItsPages(t *testing.T) {
	files := map[string]string{
		"_layouts/base.html": baseLayout,
		"category.html":      "---\nfor_each: categories\npermalink: /categories/{{ item.slug }}/\n---\n{{ item.name }}",
	}
	checked, err := renderContent(t, files, &Content{Collections: map[string]bool{"categories": true}, Unread: []string{"categories"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := checked.files["categories/soups/index.html"]; ok {
		t.Error("a publish without records made a record's page")
	}
	files["_data/categories/soups.json"] = `{"slug": "soups", "name": "Soups"}`
	files["_data/categories/salads.json"] = `{"slug": "salads", "name": "Salads"}`
	out, err := renderContent(t, files, &Content{Collections: map[string]bool{"categories": true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"soups", "salads"} {
		if _, ok := out.files["categories/"+slug+"/index.html"]; !ok {
			t.Errorf("no page for %s: %v", slug, slices.Sorted(maps.Keys(out.files)))
		}
	}
}
