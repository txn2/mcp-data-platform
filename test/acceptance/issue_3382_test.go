//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3382: the settings of an environment are saved from the state
// they were read in, and a change of status is taken back.
//
// Wire forms: PUT .../environments/{name} takes a JSON object: status, message
// and after as strings and internal_view as a boolean, with and without
// If-Match.

func TestIssue3382_ASettingIsNotWrittenOverSomebodyElses(t *testing.T) {
	s := site3378(t, "acc3382-", map[string]string{"index.html": "<h1>One</h1>"})
	from := asString(env3381(t, s, s.key, "prod")["version"])
	status, saved := s.based3378(t, s.key, http.MethodPut, "/environments/prod", from, map[string]any{"internal_view": true})
	want2559(t, "saving", status, http.StatusOK, saved)
	if saved["version"] != env3381(t, s, s.key, "prod")["version"] {
		t.Errorf("the answer does not carry the new version: %v", saved["_raw"])
	}
	status, late := s.based3378(t, keyAdmin2604, http.MethodPut, "/environments/prod", from, map[string]any{"internal_view": false})
	if status != http.StatusConflict || late["changed_by"] != "asset.owner@example.com" {
		t.Errorf("a save from an older state: %d %v", status, late["_raw"])
	}
}

func TestIssue3382_TakingAnEnvironmentOfflineIsTakenBackUnlessChangedSince(t *testing.T) {
	s := site3378(t, "acc3382-", map[string]string{"index.html": "<h1>One</h1>"})
	first := s.setEnv(t, s.key, "prod", map[string]any{"status": "offline", "message": "Back soon."})
	second := s.setEnv(t, s.key, "prod", map[string]any{"status": "offline", "message": "Back on Monday."})
	if status := undo3378(t, s.key, first); status != http.StatusConflict {
		t.Errorf("undo of a change that was changed since: %d", status)
	}
	undone3378(t, s.key, second)
	prod := find3378(asList(s.ok3378(t, s.key, http.MethodGet, "", nil)["environments"]), "name", "prod")
	if prod["message"] != "Back soon." {
		t.Errorf("after undo: %v", prod)
	}
}

func TestIssue3382_ASiteHasAtMostTenEnvironments(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3382-")
	after := "dev"
	for _, name := range []string{"e3", "e4", "e5", "e6", "e7", "e8", "e9", "e10"} {
		s.setEnv(t, s.key, name, map[string]any{"after": after})
		after = name
	}
	if said := s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodPut, "/environments/e11", map[string]any{"after": after}); !strings.Contains(said, "10 environments") {
		t.Errorf("an eleventh: %q", said)
	}
}
