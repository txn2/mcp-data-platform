//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3149: a for_each over categories or tags walks a collection
// of that name when the site has one, warns when the pages also carry the
// field, and walks the pages' field when there is no such collection.
//
// Wire forms: manage_site update takes media as a list of objects whose
// content is a boolean; publish takes files as a list of objects whose path
// and content are strings. A record is a JSON file uploaded to POST
// /api/v1/resources. Each is sent in the one form its schema admits.

const category3149 = "---\nfor_each: categories\npermalink: /categories/{{ item.slug }}/\n---\n<h1>{{ item.name }}</h1>"

// served3149 publishes files on a new site, promotes dev to stage at a public
// domain, and answers the site and the publish's answer.
func served3149(t *testing.T, files []map[string]any, mount map[string]any) (*site2604, map[string]any) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3149-")
	// A _layouts folder makes the release render: a tree with none is served
	// as it was published.
	files = append([]map[string]any{{"path": "_layouts/plain.html", "content": "{{ content }}"}}, files...)
	c := connectAs(t, keyOwner2604)
	if mount != nil {
		c.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{mount}})
	}
	published := c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": files})
	s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, s.name, "stage")
	s.promote(t, "dev", "stage")
	s.publicDomain(t, "stage")
	return s, published
}

// TestIssue3149_AMountedCategoriesFolderMakesItsPages is the ticket's example:
// a content folder categories/ with soups, salads and desserts, and a
// category.html with for_each: categories, makes the three category pages.
func TestIssue3149_AMountedCategoriesFolderMakesItsPages(t *testing.T) {
	lib := newLibrary2591(t, keyOwner2604)
	for _, c := range []string{"Soups", "Salads", "Desserts"} {
		slug := strings.ToLower(c)
		lib.upload(t, keyOwner2604, "categories", slug+".json", "application/json", []byte(`{"slug":"`+slug+`","name":"`+c+`"}`))
	}
	mount := lib.mount("/content/")
	mount["content"] = true
	s, _ := served3149(t, []map[string]any{
		{"path": "index.html", "content": "<h1>Recipes</h1>"},
		{"path": "category.html", "content": category3149},
	}, mount)
	for _, c := range []string{"Soups", "Salads", "Desserts"} {
		shows2955(t, s, "/categories/"+strings.ToLower(c)+"/", "<h1>"+c+"</h1>")
	}
}

// TestIssue3149_ACollectionBesidePagesThatCarryTheFieldIsWarned: a _data
// categories collection makes its pages, and the publish warns, naming
// categories and the collection, because the site's pages carry categories
// too.
func TestIssue3149_ACollectionBesidePagesThatCarryTheFieldIsWarned(t *testing.T) {
	s, published := served3149(t, []map[string]any{
		{"path": "_data/categories/soups.json", "content": `{"slug":"soups","name":"Soups"}`},
		{"path": "post.html", "content": "---\ncategories: [News]\n---\n<p>post</p>"},
		{"path": "category.html", "content": category3149},
	}, nil)
	warnings := asJSON(published["warnings"])
	if !strings.Contains(warnings, "category.html") || !strings.Contains(warnings, "_data/categories") || !strings.Contains(warnings, "wins over") {
		t.Errorf("the publish does not warn of the clash, naming the collection: %v", published["warnings"])
	}
	shows2955(t, s, "/categories/soups/", "<h1>Soups</h1>")
}

// TestIssue3149_WithNoCollectionTheTaxonomyStays: a site with no categories
// collection keeps making a page per value of its pages' categories field.
func TestIssue3149_WithNoCollectionTheTaxonomyStays(t *testing.T) {
	s, published := served3149(t, []map[string]any{
		{"path": "a.html", "content": "---\ncategories: [Soups]\n---\n<p>a</p>"},
		{"path": "b.html", "content": "---\ncategories: [Salads]\n---\n<p>b</p>"},
		{"path": "category.html", "content": category3149},
	}, nil)
	shows2955(t, s, "/categories/soups/", "<h1>Soups</h1>")
	shows2955(t, s, "/categories/salads/", "<h1>Salads</h1>")
	if strings.Contains(asJSON(published["warnings"]), "wins over") {
		t.Errorf("a site with no collection was warned of a clash: %v", published["warnings"])
	}
	if r := getMedia2591(t, s, "/categories/desserts/", nil); r.status != http.StatusNotFound {
		t.Errorf("a category no page carries answers %d", r.status)
	}
}
