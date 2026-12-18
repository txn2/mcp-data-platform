//go:build integration

package acceptance

import (
	"encoding/json"
	"strings"
	"testing"
)

// Acceptance for #3143: manage_project answers portal_url, the absolute
// address on the deployment's portal host a person opens a project or one of
// its pages at; a project's page links inside its project; fetch of that
// page's reference and a search hit on it answer the same address.
//
// Wire forms: manage_project takes command, project, name, description,
// page, title and body as strings; fetch takes reference and purpose as
// strings; search takes intent and purpose as strings and sources as a JSON
// array of strings; all sent as literal tools/call params, the only forms
// their schemas admit.

// findString3143 is the first string under key anywhere in v.
func findString3143(v any, key string) string {
	switch x := v.(type) {
	case map[string]any:
		if s, ok := x[key].(string); ok && s != "" {
			return s
		}
		for _, e := range x {
			if s := findString3143(e, key); s != "" {
				return s
			}
		}
	case []any:
		for _, e := range x {
			if s := findString3143(e, key); s != "" {
				return s
			}
		}
	}
	return ""
}

// TestIssue3143_ProjectAndPageAnswerTheirPortalAddress: create, get, add_page,
// read_page and knowledge answer portal_url, absolute, on the portal host; a
// page's address is inside its project.
func TestIssue3143_ProjectAndPageAnswerTheirPortalAddress(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	name := "Acceptance 3143 " + unique1579()
	created := c.call("manage_project", map[string]any{"command": "create", "name": name, "description": "Acceptance #3143"})
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("create answered no id: %v", created)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_project", map[string]any{"command": "delete", "project": id}) })
	projectURL, _ := created["portal_url"].(string)
	if !strings.HasPrefix(projectURL, "http") || !strings.HasSuffix(projectURL, "/portal/projects/"+id) {
		t.Fatalf("create answered portal_url %q, want an absolute address ending /portal/projects/%s", projectURL, id)
	}
	if got := findString3143(c.call("manage_project", map[string]any{"command": "get", "project": id}), "portal_url"); got != projectURL {
		t.Errorf("get answered portal_url %q, create %q", got, projectURL)
	}

	added := c.call("manage_project", map[string]any{"command": "add_page", "project": id, "title": "Runbook " + unique1579(), "body": "Acceptance #3143 page."})
	pageID, _ := added["page_id"].(string)
	pageURL, _ := added["portal_url"].(string)
	if pageID == "" || pageURL != projectURL+"/knowledge/"+pageID {
		t.Fatalf("add_page answered %v, want portal_url %s/knowledge/<page_id>", added, projectURL)
	}
	if got := findString3143(c.call("manage_project", map[string]any{"command": "read_page", "project": id, "page": pageID}), "portal_url"); got != pageURL {
		t.Errorf("read_page answered portal_url %q, add_page %q", got, pageURL)
	}
	_, text, err := c.callRaw("manage_project", map[string]any{"command": "knowledge", "project": id})
	if err != nil || !strings.Contains(text, pageURL) {
		t.Errorf("knowledge does not list the page's portal_url %s: %v %s", pageURL, err, firstRunes(text, 400))
	}

	fetched := c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:" + pageID, "purpose": "Acceptance #3143: the page's portal address."})
	if got := findString3143(fetched, "portal_url"); got != pageURL {
		t.Errorf("fetch of the page answered portal_url %q, want %q", got, pageURL)
	}
}

// TestIssue3143_SearchHitCarriesThePageAddress: a search hit on a project's
// page carries the same portal_url, once the page is indexed.
func TestIssue3143_SearchHitCarriesThePageAddress(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	id := project2892(t, c, "Acceptance 3143 search", "")
	word := "zephyrine" + strings.ReplaceAll(unique1579(), "-", "")
	added := c.call("manage_project", map[string]any{"command": "add_page", "project": id, "title": "Glossary " + word, "body": "The " + word + " term, for acceptance #3143."})
	pageID, _ := added["page_id"].(string)
	want, _ := added["portal_url"].(string)
	if pageID == "" || want == "" {
		t.Fatalf("add_page answered %v", added)
	}
	waitFor(t, "a search hit on the page carrying its portal_url", func() (bool, string) {
		out := c.call("search", map[string]any{"intent": "Glossary " + word, "purpose": "Acceptance #3143: a page's hit carries its address."})
		raw, _ := json.Marshal(out)
		groups, _ := out["groups"].([]any)
		for _, g := range groups {
			group, _ := g.(map[string]any)
			hits, _ := group["hits"].([]any)
			for _, h := range hits {
				hit, _ := h.(map[string]any)
				if ref, _ := hit["ref"].(string); strings.Contains(ref, pageID) {
					return hit["portal_url"] == want, string(raw)
				}
			}
		}
		return false, firstRunes(string(raw), 400)
	})
}
