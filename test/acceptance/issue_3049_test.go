//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// #3049: a webhook source with the longest name a source may have is deleted,
// and its records with it.
//
// Wire forms: the admin route takes one JSON object; the delete takes none.

func TestIssue3049_ASourceWithTheLongestNameIsDeleted(t *testing.T) {
	c := connect(t)
	name := issue1870Name("acc-3049")
	name += "-" + strings.Repeat("a", 62-len(name))
	status, out := c.rest(http.MethodPost, "/api/v1/admin/webhooks/sources", jsonBody(t, issue1870HMAC(name, "secret-3049", map[string]any{})))
	if status != http.StatusCreated {
		t.Fatalf("creating a source with a %d-character name: %d %v", len(name), status, out)
	}
	if status, out = c.rest(http.MethodDelete, "/api/v1/admin/webhooks/sources/"+name, http.NoBody); status != http.StatusNoContent {
		t.Fatalf("deleting it: %d %v", status, out)
	}
	if status, _ = c.rest(http.MethodGet, "/api/v1/admin/webhooks/sources/"+name, http.NoBody); status != http.StatusNotFound {
		t.Errorf("reading it after the delete: %d, want 404", status)
	}
}
