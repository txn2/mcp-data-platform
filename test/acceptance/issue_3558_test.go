//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3558: a project's Work board, a work item and an epic open
// from a link and after a reload. That each address is known to the portal,
// that an unknown one under a project is not, and that a new tab without an
// entry fails, are the vitest cases of ui/src/lib/portalRoutes.test.ts; this
// criterion holds the server to its half of a reload: each address is served
// the portal, and what it names is there to read.
//
// Wire forms: GET /api/v1/portal/projects/{id}/work and /work/{ref} take no
// parameters; manage_project work_create is sent title, a string.

func TestIssue3558_AProjectsWorkOpensAfterAReload(t *testing.T) {
	w := newWork3259(t, "Reload")
	item := asString(w.item(t, map[string]any{"title": "Order the signs"})["reference"])
	epic := asString(w.get(t, w.lead, item)["epic_reference"])
	if epic == "" {
		t.Fatalf("%s names no epic", item)
	}
	for _, ref := range []string{"", "/" + item, "/" + epic} {
		page := endpointRequest(t, w.lead.base, http.MethodGet, "/portal/projects/"+w.id+"/work"+ref, nil, "")
		if page.status != http.StatusOK || !strings.Contains(page.header.Get("Content-Type"), "text/html") || !strings.Contains(page.body, `id="root"`) {
			t.Errorf("reloading /work%s: %d %s", ref, page.status, page.header.Get("Content-Type"))
		}
		if status, out := w.lead.rest(http.MethodGet, w.path("/work"+ref), http.NoBody); status != http.StatusOK {
			t.Errorf("what /work%s names: %d %v", ref, status, out)
		}
	}
}
