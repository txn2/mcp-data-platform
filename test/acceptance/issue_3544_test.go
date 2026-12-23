//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3544: the name New folder suggests is accepted as it is, and
// a name with capitals or spaces is saved as the one shown under the field.
// The suggestion, the name shown while typing and Rename are the vitest cases
// of ui/src/pages/resources (parts/pathRules.test.ts, browser/model.test.ts,
// ResourcesPage.test.tsx); these criteria hold the names the page sends to the
// server that decides.
//
// Wire forms: POST and DELETE /api/v1/resources/folders take a JSON object of
// scope and path strings; POST /api/v1/resources/folders/move takes scope,
// from and to strings.

func TestIssue3544_TheNamesThePageSendsAreAccepted(t *testing.T) {
	c := connect(t)
	const route = "/api/v1/resources/folders"
	root := "acc-3544-" + unique1579()
	at := func(path string) map[string]any { return map[string]any{"scope": "global", "path": path} }
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, route, jsonBody(t, at(root))) })
	// What the page suggests, the second suggestion beside it, and what it
	// makes of "Spring Photos (2026)".
	for _, name := range []string{"new-folder", "new-folder-2", "spring-photos-2026"} {
		if status, out := c.rest(http.MethodPost, route, jsonBody(t, at(root+"/"+name))); status != http.StatusCreated || out["path"] != root+"/"+name {
			t.Errorf("creating %q: %d %v", name, status, out)
		}
	}
	// A name typed as it is written is still refused, which is why the page
	// converts it before saving.
	if status, out := c.rest(http.MethodPost, route, jsonBody(t, at(root+"/Spring Photos"))); status != http.StatusBadRequest {
		t.Errorf("creating \"Spring Photos\" unconverted: %d %v", status, out)
	}
	// Renaming sends the converted name too.
	status, out := c.rest(http.MethodPost, route+"/move", jsonBody(t, map[string]any{
		"scope": "global", "from": root + "/new-folder", "to": root + "/monthly-reports",
	}))
	if !succeeded(status) {
		t.Errorf("renaming new-folder to monthly-reports: %d %v", status, out)
	}
}
