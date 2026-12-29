//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3024: a publish checks a release with every content
// collection empty and says so, naming the collection, when a template fails
// on one; a guarded template publishes and the environment serves its
// listing from the mounted records; a rendered read returns what the
// environment serves, not the empty publish-time page; and the CMS guide says
// templates must handle an empty collection.
//
// Wire forms: manage_site takes command, site and note as JSON strings and
// files as a list of objects whose path and content are strings, and media as
// a list of objects whose content is a boolean; manage_site takes action,
// asset_id and find as JSON strings and rendered as a JSON boolean; fetch
// takes reference and purpose as strings. A record is a JSON file uploaded to
// POST /api/v1/resources. No parameter this change touches admits a second
// form.

const (
	layout3024    = "<html><body>{{ content }}</body></html>"
	unguarded3024 = "---\nlayout: base\n---\n{% assign posts = site.data.posts %}<p>{{ posts.first.date | date: \"%Y\" }}</p>"
	guarded3024   = "---\nlayout: base\n---\n{% assign posts = site.data.posts %}{% if posts.first %}<p>Latest {{ posts.first.date | date: \"%Y\" }}</p>{% endif %}" +
		"<ul>{% for p in posts %}<li>{{ p.title }}</li>{% endfor %}</ul>"
)

func files3024(listing string) []map[string]any {
	return []map[string]any{
		{"path": "_layouts/base.html", "content": layout3024},
		{"path": "blog/index.html", "content": listing},
	}
}

// contentSite3024 is a site whose posts come from a mounted content folder
// holding one record.
func contentSite3024(t *testing.T) (*site2604, *client) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3024-")
	lib := newLibrary2591(t, keyOwner2604)
	lib.post(t, "launch.json", `{"title":"Launch day","date":"2026-12-01"}`)
	mount := lib.mount("/content/")
	mount["content"] = true
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{mount}})
	return s, c
}

// Criterion 1: a template that reads a field of the first record of posts
// fails the publish, naming posts and saying collections are empty there.
func TestIssue3024_APublishSaysTheCollectionIsEmpty(t *testing.T) {
	s, c := contentSite3024(t)
	res, text, err := c.callRaw("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "unguarded", "files": files3024(unguarded3024)})
	if err != nil {
		t.Fatalf("publish: transport error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("a template that fails on an empty collection published: %s", text)
	}
	for _, want := range []string{`"posts"`, "content collections are empty while a publish is checked", "blog/index.html"} {
		if !strings.Contains(text, want) {
			t.Errorf("the refusal lacks %q: %s", want, text)
		}
	}
}

// Criteria 2 and 3: the guarded template publishes, the environment serves the
// listing from its records, and a rendered read returns that page.
func TestIssue3024_ARenderedReadIsWhatTheEnvironmentServes(t *testing.T) {
	s, c := contentSite3024(t)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "guarded", "files": files3024(guarded3024)})
	s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, s.name, "stage")
	s.promote(t, "dev", "stage")
	s.publicDomain(t, "stage")
	shows2955(t, s, "/blog/", "<li>Launch day</li>")

	got, _ := c.call("manage_site", map[string]any{"command": "get_content", "site": s.name, "environment": "stage", "path": "blog/index.html", "rendered": true})["content"].(string)
	if !strings.Contains(got, "<li>Launch day</li>") || !strings.Contains(got, "Latest 2026") {
		t.Errorf("the rendered read is not the page the environment serves: %s", got)
	}
	found := asJSON(c.call("manage_site", map[string]any{"command": "locate", "site": s.name, "environment": "stage", "find": "Launch day", "rendered": true})["files"])
	if !strings.Contains(found, "blog/index.html") {
		t.Errorf("locate over the rendered files does not find the record's page: %s", found)
	}
	if source, _ := c.call("manage_site", map[string]any{"command": "get_content", "site": s.name, "environment": "stage", "path": "blog/index.html"})["content"].(string); strings.Contains(source, "Launch day") {
		t.Errorf("a read without rendered reads the source, as before: %s", source)
	}
}

// Criterion 4: the CMS guide says templates must handle an empty collection.
func TestIssue3024_TheGuideSaysTemplatesHandleAnEmptyCollection(t *testing.T) {
	raw := asJSON(connect(t).call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-building-a-cms", "purpose": "Acceptance #3024: what a publish reads of content."}))
	for _, want := range []string{"Templates must work with an empty collection", "if posts.first"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the guide lacks %q", want)
		}
	}
}
