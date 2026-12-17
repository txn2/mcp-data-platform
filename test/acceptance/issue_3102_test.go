//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3102: a release export's answer never invites a second
// export to the same name, which the same route refuses; it says an export
// never replaces a file and that another export takes another filename.
//
// Wire forms: manage_site takes command, site and environment as strings and
// release as an integer; the portal route POST
// /api/v1/portal/sites/{site}/releases/{n}/export takes a JSON object whose
// filename is a string.

// says3102 checks one export answer's resource message.
func says3102(t *testing.T, where string, out map[string]any) {
	t.Helper()
	msg := asString(asMap(out["resource"])["message"])
	if strings.Contains(msg, "same path again") || strings.Contains(msg, "next version") {
		t.Errorf("%s: the answer invites a second export to the same name: %s", where, msg)
	}
	if !strings.Contains(msg, "to export again, give another filename") {
		t.Errorf("%s: the answer does not say a later export takes another name: %s", where, msg)
	}
}

// TestIssue3102_TheAnswerNamesAnotherFilename: the tool's and the portal's
// answers say what the route does, and the second export it describes as
// refused is refused.
func TestIssue3102_TheAnswerNamesAnotherFilename(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "exp3102-")
	owner := connectAs(t, keyOwner2604)
	publish3093(t, owner, s.name)

	out, _ := export3093(t, owner, map[string]any{"site": s.name, "environment": "dev"})
	says3102(t, "manage_site export", out)
	taken, text, err := owner.callRaw("manage_site", map[string]any{"command": "export", "site": s.name, "release": 1})
	if err != nil || !taken.IsError || !strings.Contains(text, "Choose another name") {
		t.Errorf("a second export to the same name answered %v %s", err, firstRunes(text, 300))
	}

	status, got := s.rest(t, keyOwner2604, http.MethodPost, "/releases/1/export", map[string]any{"filename": "portal-3102.zip"})
	want2559(t, "Download release", status, http.StatusOK, got)
	ref := asString(got["reference"])
	t.Cleanup(func() {
		_, _, _ = owner.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref})
	})
	says3102(t, "the portal's Download release", got)
}
