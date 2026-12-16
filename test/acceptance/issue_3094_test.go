//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3094: a publish's dry run renders the content templates with
// the target environment's records, as the publish does, and lists those pages
// as outputs marked from_content, never as removed. A post whose record is
// deleted from dev's content folder is listed as removed; a site with no
// content folders answers as before; and the portal's save check, the route
// the Save dialog calls, carries the same split.
//
// Wire forms: manage_site takes command, site and note as JSON strings, base
// as a JSON number, dry_run as a JSON boolean, files as a list of objects whose
// path and content are strings and whose delete is a boolean, and media as a
// list of objects whose content is a boolean. PUT
// /api/v1/portal/sites/{site}/file takes a JSON body with path and content as
// strings, base as a number and dry_run as a boolean. manage_resource delete
// takes reference as a string and force as a boolean. A record is a JSON file
// uploaded to POST /api/v1/resources. dry_run admits only a boolean, so no
// parameter this change touches admits a second form.

const (
	posts3094    = 25
	template3094 = "---\nfor_each: posts\npermalink: /blog/{{ item.slug }}/\n---\n<html><body><h1>{{ item.title }}</h1></body></html>"
	edited3094   = "---\nfor_each: posts\npermalink: /blog/{{ item.slug }}/\n---\n<html><body><h1 class=\"post-title\">{{ item.title }}</h1></body></html>"
	// title3094 is in every record, and so never in a dry run's answer,
	// which lists paths only.
	title3094 = "Acceptance post 3094 title"
)

func slug3094(i int) string    { return fmt.Sprintf("post-%02d", i) }
func address3094(i int) string { return "blog/" + slug3094(i) + "/index.html" }

// blog3094 is a site whose 25 posts dev serves as static pages, with a content
// folder mounted that holds a record for each of them; ids are the records'
// resource ids by post number.
func blog3094(t *testing.T) (*site2604, *client, map[int]string) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3094-")
	lib := newLibrary2591(t, keyOwner2604)
	ids := map[int]string{}
	// A site is rendered only when it has a _layouts folder (docs/server/sites.md).
	files := []map[string]any{
		{"path": "_layouts/plain.html", "content": "{{ content }}"},
		{"path": "index.html", "content": "<html><body><h1>Blog</h1></body></html>"},
	}
	for i := 1; i <= posts3094; i++ {
		ids[i] = lib.post(t, slug3094(i)+".json", fmt.Sprintf(`{"title":"%s %02d"}`, title3094, i))
		files = append(files, map[string]any{"path": address3094(i), "content": fmt.Sprintf("<html><body><h1>Static %02d</h1></body></html>", i)})
	}
	mount := lib.mount("/content/")
	mount["content"] = true
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{mount}})
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "static blog", "files": files})
	return s, c, ids
}

// move3094 is the publish that moves the blog from static pages to post.html.
func move3094(s *site2604, dryRun bool) map[string]any {
	files := []map[string]any{{"path": "post.html", "content": template3094}}
	for i := 1; i <= posts3094; i++ {
		files = append(files, map[string]any{"path": address3094(i), "delete": true})
	}
	return map[string]any{"command": "publish", "site": s.name, "base": 1, "note": "posts from content", "dry_run": dryRun, "files": files}
}

func strings3094(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

// split3094 is a dry run's outputs and the from_content part of them.
func split3094(t *testing.T, answer map[string]any) (outputs, fromContent map[string]any) {
	t.Helper()
	outputs, _ = answer["outputs"].(map[string]any)
	if outputs == nil {
		t.Fatalf("the dry run lists no outputs: %s", asJSON(answer))
	}
	fromContent, _ = outputs["from_content"].(map[string]any)
	if fromContent == nil {
		t.Fatalf("the dry run marks no output from_content: %s", asJSON(answer))
	}
	return outputs, fromContent
}

// Criterion 1: the move's dry run to dev lists the 25 post addresses as
// outputs marked from_content and none of them as removed; it stores nothing,
// and the publish that follows serves what it listed.
func TestIssue3094_ContentPagesAreListedFromContentNotRemoved(t *testing.T) {
	s, c, _ := blog3094(t)
	answer := c.call("manage_site", move3094(s, true))
	outputs, fromContent := split3094(t, answer)
	pages, removed := strings3094(fromContent["pages"]), strings3094(outputs["removed"])
	for i := 1; i <= posts3094; i++ {
		if !slices.Contains(pages, address3094(i)) {
			t.Errorf("%s is not listed from_content: %v", address3094(i), pages)
		}
		if slices.Contains(removed, address3094(i)) {
			t.Errorf("%s is listed as removed, but the publish serves it", address3094(i))
		}
	}
	if total := fmt.Sprint(fromContent["total"]); total != fmt.Sprint(posts3094) {
		t.Errorf("from_content total is %s, want %d", total, posts3094)
	}
	if env, collections, templates := fromContent["environment"], strings3094(fromContent["collections"]), strings3094(fromContent["templates"]); env != "dev" ||
		!slices.Equal(collections, []string{"posts"}) || !slices.Equal(templates, []string{"post.html"}) {
		t.Errorf("from_content names environment %v, collections %v and templates %v; want dev, [posts], [post.html]", env, collections, templates)
	}
	if got := strings3094(fromContent["removed"]); len(got) != 0 {
		t.Errorf("no record is gone, but from_content lists removed pages: %v", got)
	}
	if raw := asJSON(answer); strings.Contains(raw, title3094) {
		t.Errorf("the dry run answer carries a record's text: %s", raw)
	}

	published := c.call("manage_site", move3094(s, false))
	release, _ := published["release"].(map[string]any)
	if n := fmt.Sprint(release["number"]); n != "2" {
		t.Errorf("the publish after the dry run made release %s, want 2: the dry run stored a release", n)
	}
	served, _ := c.call("manage_asset", map[string]any{"action": "get_content", "asset_id": "mcp:site:" + s.name + "/dev/" + address3094(7), "rendered": true})["content"].(string)
	if !strings.Contains(served, fmt.Sprintf("%s 07", title3094)) {
		t.Errorf("dev does not serve the post from its record after the publish: %s", served)
	}
}

// Criterion 2: a post whose record is deleted from dev's content folder is
// listed as removed in the next dry run, and is no longer from_content.
func TestIssue3094_APostWhoseRecordIsDeletedIsRemoved(t *testing.T) {
	s, c, ids := blog3094(t)
	c.call("manage_resource", map[string]any{"action": "delete", "reference": "mcp:resource:" + ids[posts3094], "force": true})
	outputs, fromContent := split3094(t, c.call("manage_site", move3094(s, true)))
	gone := address3094(posts3094)
	if removed := strings3094(outputs["removed"]); !slices.Contains(removed, gone) {
		t.Errorf("%s, whose record is gone, is not listed as removed: %v", gone, removed)
	}
	pages := strings3094(fromContent["pages"])
	if slices.Contains(pages, gone) {
		t.Errorf("%s is still listed from_content after its record was deleted", gone)
	}
	if len(pages) != posts3094-1 {
		t.Errorf("from_content lists %d pages, want %d: %v", len(pages), posts3094-1, pages)
	}
}

// Criterion 3: a dry run of a site with no content folders is unchanged: the
// removed page is listed and counted, and nothing is marked from_content.
func TestIssue3094_ASiteWithoutContentFoldersIsUnchanged(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3094-plain-")
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{
		{"path": "index.html", "content": "<h1>Home</h1>"}, {"path": "blog/one/index.html", "content": "<h1>One</h1>"},
	}})
	answer := c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "dry_run": true, "files": []map[string]any{
		{"path": "blog/one/index.html", "delete": true},
	}})
	outputs, _ := answer["outputs"].(map[string]any)
	if removed := strings3094(outputs["removed"]); !slices.Equal(removed, []string{"blog/one/index.html"}) {
		t.Errorf("the removed page is not listed as before: %s", asJSON(answer))
	}
	if n := fmt.Sprint(answer["outputs_changed"]); n != "1" {
		t.Errorf("outputs_changed is %s, want 1", n)
	}
	if strings.Contains(asJSON(answer), "from_content") {
		t.Errorf("a site with no content folders marks outputs from_content: %s", asJSON(answer))
	}
}

// Criterion 4: the portal's save check (PUT .../file with dry_run, which the
// Save dialog calls) carries the content pages under their own key, so the
// dialog shows them under their own label and never as removed.
func TestIssue3094_ThePortalSaveCheckListsContentPagesApart(t *testing.T) {
	s, c, _ := blog3094(t)
	c.call("manage_site", move3094(s, false))
	status, answer := s.rest(t, keyOwner2604, http.MethodPut, "/file", map[string]any{
		"path": "post.html", "content": edited3094, "base": 2, "dry_run": true,
	})
	if status != http.StatusOK {
		t.Fatalf("the save check answered %d: %v", status, answer)
	}
	outputs, fromContent := split3094(t, answer)
	if total := fmt.Sprint(fromContent["total"]); total != fmt.Sprint(posts3094) {
		t.Errorf("the save check counts %s pages from content, want %d: %s", total, posts3094, asJSON(answer))
	}
	removed := strings3094(outputs["removed"])
	for i := 1; i <= posts3094; i++ {
		if slices.Contains(removed, address3094(i)) {
			t.Errorf("the save check lists %s as removed", address3094(i))
		}
	}
	if changed := strings3094(outputs["changed"]); slices.Contains(changed, address3094(1)) {
		t.Errorf("a content page is counted among the release's own changes: %v", changed)
	}
	status, now := s.rest(t, keyOwner2604, http.MethodGet, "/file?path=post.html", nil)
	if status != http.StatusOK || fmt.Sprint(now["release"]) != "2" || fmt.Sprint(now["body"]) != template3094 {
		t.Errorf("the save check changed dev: %d %v", status, now)
	}
}
