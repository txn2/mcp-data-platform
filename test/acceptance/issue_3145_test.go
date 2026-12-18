//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3145: a project's page list. The portal lists the pages
// linked to a project with their whole titles and their descriptions, which
// Find a page matches; a lead pins a page and sets an order, and every team
// member reads the same pin and order; a member cannot change it.
//
// Wire forms: POST /api/v1/portal/knowledge-pages takes a JSON object {slug,
// title, summary, body, force_new}; PUT
// /api/v1/portal/projects/{id}/page-arrangement takes a JSON object {order:
// array of strings, pinned: string}; manage_project takes command, project,
// kind, item, email and role as strings, sent as literal tools/call params.

// page3145 files a knowledge page as c and removes it when the test ends.
func page3145(t *testing.T, c *client, title, summary string) string {
	t.Helper()
	slug := "acceptance-3145-" + unique1579()
	status, page := c.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{
		"slug": slug, "title": title, "summary": summary, "body": "Acceptance #3145.", "force_new": true,
	}))
	id, _ := page["id"].(string)
	if (status != http.StatusCreated && status != http.StatusOK) || id == "" {
		t.Fatalf("create page: %d %v", status, page)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+id, http.NoBody) })
	return id
}

// TestIssue3145_ALeadsPinAndOrderAreEveryMembersList: three linked pages whose
// titles share their first 30 characters come back whole, with the
// description Find a page matches; a lead's pin and order are what a member
// reads; a member's change is refused.
func TestIssue3145_ALeadsPinAndOrderAreEveryMembersList(t *testing.T) {
	lead := connect(t)
	member := connectAs(t, keyPeer2892)
	id := project2892(t, lead, "Acceptance 3145", "")
	lead.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "member"})

	prefix := "Stripe: setup for the platform " // 31 characters in common
	titles := []string{prefix + "webhooks, test and live mode", prefix + "refunds for support agents", prefix + "payouts and reconciliation"}
	word := fmt.Sprintf("chargeback%s", unique1579())
	pages := make([]string, len(titles))
	for i, title := range titles {
		summary := ""
		if i == 1 {
			summary = "When a " + word + " arrives, refund before the dispute closes."
		}
		pages[i] = page3145(t, lead, title, summary)
		lead.call("manage_project", map[string]any{"command": "link", "project": id, "kind": "knowledge_page", "item": pages[i]})
	}

	arrangement := map[string]any{"order": []string{pages[2], pages[1]}, "pinned": pages[0]}
	if status, out := portalJSON(t, lead, http.MethodPut, "/api/v1/portal/projects/"+id+"/page-arrangement", arrangement); status != http.StatusOK {
		t.Fatalf("a lead's arrangement: %d %v", status, out)
	}

	status, view := member.rest(http.MethodGet, "/api/v1/portal/projects/"+id, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the member's read of the project: %d %v", status, view)
	}
	if view["pinned_page"] != pages[0] || fmt.Sprint(view["page_order"]) != fmt.Sprint([]any{pages[2], pages[1]}) {
		t.Errorf("the member reads pinned %v and order %v, want %s first then %v", view["pinned_page"], view["page_order"], pages[0], []string{pages[2], pages[1]})
	}
	items, _ := view["items"].(map[string]any)
	linked, _ := items["knowledge_page"].([]any)
	seen := map[string]string{}
	for _, it := range linked {
		item, _ := it.(map[string]any)
		facts, _ := item["facts"].(map[string]any)
		name, _ := item["name"].(string)
		desc, _ := facts["description"].(string)
		seen[name] = desc
	}
	for _, title := range titles {
		if _, ok := seen[title]; !ok {
			t.Errorf("the linked page %q is not listed whole: %v", title, seen)
		}
	}
	if !strings.Contains(seen[titles[1]], word) {
		t.Errorf("the linked page's description, which Find a page matches, is %q; want it to hold %q", seen[titles[1]], word)
	}

	if status, out := portalJSON(t, member, http.MethodPut, "/api/v1/portal/projects/"+id+"/page-arrangement", map[string]any{"order": []string{}, "pinned": pages[1]}); status != http.StatusForbidden {
		t.Errorf("a member's arrangement answered %d %v, want 403", status, out)
	}
	if status, out := portalJSON(t, lead, http.MethodPut, "/api/v1/portal/projects/"+id+"/page-arrangement", map[string]any{"order": []string{}, "pinned": "kp_not_linked"}); status != http.StatusBadRequest {
		t.Errorf("a pin on a page not linked answered %d %v, want 400", status, out)
	}
}
