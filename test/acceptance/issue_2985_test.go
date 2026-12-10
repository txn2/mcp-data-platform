//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2985: bulk_review itemize=true suggests the knowledge pages
// each pending insight belongs to. Each insight carries candidate_pages, at
// most three, each with id, slug and title; an insight whose text matches a
// page lists that page first; a project page the caller cannot read is never
// listed; an insight close to no page carries [].
//
// The first two read real vectors and run in the embeddings environment
// (test/acceptance/environments.txt); the plain stack, with no embedder, has
// every insight carry candidate_pages [].
//
// Wire forms: apply_knowledge takes action as a string, itemize as a JSON
// boolean and limit and offset as JSON numbers; memory_capture takes type,
// content, category and confidence as strings; POST
// /api/v1/portal/knowledge-pages and POST /api/v1/portal/projects/{id}/knowledge
// take JSON objects of strings.

// candidates2985 pages through the itemized review queue and returns the
// candidate pages of the insight with id, reporting whether it was found.
func candidates2985(t *testing.T, c *client, id string) ([]any, bool) {
	t.Helper()
	offset := 0
	for range 50 {
		out := c.call("apply_knowledge", map[string]any{"action": "bulk_review", "itemize": true, "limit": 100, "offset": offset})
		list, _ := out["insights"].([]any)
		for _, raw := range list {
			if in, _ := raw.(map[string]any); asString(in["id"]) == id {
				pages, ok := in["candidate_pages"].([]any)
				return pages, ok
			}
		}
		next, ok := out["next_offset"].(float64)
		if !ok {
			break
		}
		offset = int(next)
	}
	t.Fatalf("insight %s is not in the review queue", id)
	return nil, false
}

func TestIssue2985_AnInsightListsThePageItBelongsTo(t *testing.T) {
	c := connect(t)
	stamp := time.Now().UnixNano()
	topic := fmt.Sprintf("Zephyrine loyalty tiers %d", stamp)
	status, page := c.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{
		"title": topic, "summary": "How Zephyrine loyalty tiers are earned and lost.",
		"body": "# " + topic + "\n\nZephyrine loyalty tiers are earned by points: bronze at 100, silver at 500, gold at 2000. A tier is lost after twelve months without a purchase.",
	}))
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("creating the page: %d %v", status, page)
	}
	pageID := asString(page["id"])
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+pageID, nil) })
	insight := captureMemory1625(t, c, "Zephyrine loyalty tiers: gold now needs 2500 points, not 2000, and a tier is lost after twelve months without a purchase.", "business_knowledge", nil)
	loose := captureMemory1625(t, c, fmt.Sprintf("Acceptance #2985: the loading dock door sticks in cold weather (%d).", stamp), "business_knowledge", nil)

	waitFor(t, "the insight's candidate pages (the page is embedded in the background)", func() (bool, string) {
		pages, ok := candidates2985(t, c, insight)
		if !ok || len(pages) == 0 {
			return false, "no candidate pages yet"
		}
		first, _ := pages[0].(map[string]any)
		if asString(first["id"]) != pageID {
			return false, "the page is not first: " + text2892(pages)
		}
		if len(pages) > 3 || asString(first["slug"]) == "" || asString(first["title"]) != topic {
			return false, "the candidate's fields: " + text2892(pages)
		}
		return true, ""
	})
	pages, ok := candidates2985(t, c, loose)
	if !ok {
		t.Fatalf("an insight carries no candidate_pages list")
	}
	if strings.Contains(text2892(pages), pageID) {
		t.Errorf("an unrelated insight lists the page: %v", pages)
	}
}

func TestIssue2985_AProjectPageTheCallerCannotReadIsNotListed(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, keyOwner2892)
	id := project2892(t, owner, "Loyalty", "")
	stamp := time.Now().UnixNano()
	topic := fmt.Sprintf("Quillmoor gift card expiry %d", stamp)
	status, created := owner.rest(http.MethodPost, "/api/v1/portal/projects/"+id+"/knowledge", jsonBody(t, map[string]any{
		"title": topic, "body": "Quillmoor gift cards expire after 36 months; the balance is kept for a further year on request.",
	}))
	if status != http.StatusCreated {
		t.Fatalf("the project page: %d %v", status, created)
	}
	page := asString(created["id"])
	insight := captureMemory1625(t, admin, "Quillmoor gift cards now expire after 36 months and a balance is kept a further year on request.", "business_knowledge", nil)
	peer := connectAs(t, keyPeer2892)
	// The administrator, who reads every project, may be offered it; the
	// peer, on no team of the project, never is.
	waitFor(t, "the project page embedded and offered to the administrator", func() (bool, string) {
		pages, _ := candidates2985(t, admin, insight)
		return strings.Contains(text2892(pages), page), text2892(pages)
	})
	if pages, _ := candidates2985(t, peer, insight); strings.Contains(text2892(pages), page) {
		t.Errorf("a project page the peer cannot read is listed: %v", pages)
	}
}

func TestIssue2985_WithNoEmbedderEveryInsightCarriesAnEmptyList(t *testing.T) {
	c := connect(t)
	id := captureMemory1625(t, c, fmt.Sprintf("Acceptance #2985: a pending insight on a stack with no embedder (%d).", time.Now().UnixNano()), "business_knowledge", nil)
	pages, ok := candidates2985(t, c, id)
	if !ok || pages == nil || len(pages) != 0 {
		t.Errorf("candidate_pages = %v (present %v), want []", pages, ok)
	}
}
