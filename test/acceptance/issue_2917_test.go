//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2917: apply_knowledge changes part of a knowledge page.
//
// Wire forms: apply_knowledge takes action, sink and changeset_id as strings,
// confirm as a boolean, and page as an object whose id is a string, sent as the
// page's id, its slug and its mcp:knowledge_page reference, edits a list of
// objects whose find and replace are strings, base_version a number and
// references a list of strings, each naming a page by id and by slug. fetch
// takes reference as a string.

func apply2917(page map[string]any) map[string]any {
	return map[string]any{"action": "apply", "sink": "knowledge_page", "confirm": true, "page": page}
}

func fetch2917(t *testing.T, c *client, ref string) map[string]any {
	t.Helper()
	out := c.call("fetch", map[string]any{"reference": ref, "purpose": "Reading the page this criterion changes."})
	if doc, ok := out["document"].(map[string]any); ok {
		return doc
	}
	return out
}

func refused2917(t *testing.T, c *client, page map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw("apply_knowledge", apply2917(page))
	if err != nil || !res.IsError {
		t.Fatalf("apply_knowledge %v was not refused: %v %s", page, err, text)
	}
	return text
}

func TestIssue2917_AFindAndAReplaceChangeOneSentence(t *testing.T) {
	c := connect(t)
	slug := "acc-2917-" + unique1579()
	made := c.call("apply_knowledge", apply2917(map[string]any{
		"slug": slug, "title": "Acceptance " + slug, "summary": "When support answers.", "tags": []string{"support"},
		"body": "# Support\n\nSupport answers until noon.\n", "references": []string{"mcp:knowledge_page:platform-pages-and-sites"}, "force_new": true,
	}))
	id, _ := made["page_id"].(string)
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+id, http.NoBody) })

	// The reference named by slug is stored by id.
	_, refs := c.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+id+"/refs", http.NoBody)
	if !strings.Contains(asJSON(refs), "platform-pages-and-sites") && !strings.Contains(asJSON(refs), "kp_") {
		t.Errorf("the page named by its slug is not cited: %v", refs)
	}
	before := fetch2917(t, c, "mcp:knowledge_page:"+id)
	if before["slug"] != slug || before["version"] != float64(1) {
		t.Fatalf("fetch carries slug %v and version %v: %v", before["slug"], before["version"], before)
	}
	portal := func() string {
		_, page := c.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+id, http.NoBody)
		return asJSON([]any{page["title"], page["summary"], page["tags"]})
	}
	was, words := portal(), []string{"noon", "one", "two", "three"}
	_, refsWere := c.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+id+"/refs", http.NoBody)
	var changeset string
	for i, key := range []string{id, slug, "mcp:knowledge_page:" + slug} {
		out := c.call("apply_knowledge", apply2917(map[string]any{"id": key, "edits": editOf(words[i], words[i+1])}))
		if out["version"] != float64(i+2) || !strings.Contains(asJSON(out["diff"]), "+Support answers until "+words[i+1]) {
			t.Fatalf("an edit by %s: %v", key, out)
		}
		changeset, _ = out["changeset_id"].(string)
	}
	body := func() string { b, _ := fetch2917(t, c, "mcp:knowledge_page:"+slug)["body"].(string); return b }
	if got := body(); got != "# Support\n\nSupport answers until three.\n" {
		t.Errorf("the body reads %q", got)
	}
	_, refsAre := c.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+id+"/refs", http.NoBody)
	if now := portal(); now != was || asJSON(refsAre) != asJSON(refsWere) {
		t.Errorf("an edit changed more than the sentence: %s, want %s; references %s, want %s", now, was, asJSON(refsAre), asJSON(refsWere))
	}

	if text := refused2917(t, c, map[string]any{"id": id, "base_version": 1, "edits": editOf("three", "four")}); !strings.Contains(text, "version 1") {
		t.Errorf("an edit against an outdated version: %s", text)
	}
	if text := refused2917(t, c, map[string]any{"id": "platform-pages-and-sites", "edits": editOf("the", "a")}); !strings.Contains(text, "read-only") {
		t.Errorf("an edit of a built-in page: %s", text)
	}
	c.call("apply_knowledge", map[string]any{"action": "rollback", "changeset_id": changeset, "confirm": true})
	if got := body(); got != "# Support\n\nSupport answers until two.\n" {
		t.Errorf("the rollback left the body %q", got)
	}
}
