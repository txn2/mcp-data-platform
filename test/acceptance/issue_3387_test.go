//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3387: a site is shared with several people, a persona or a
// project's team at once, each is told how it went, and all of it is one step
// back.
//
// Wire forms: POST .../access/share takes a JSON object: emails, personas and
// environments as lists of strings, project, level and message as strings and
// notify as a boolean.

func TestIssue3387_SharingWithSeveralSaysHowEachWent(t *testing.T) {
	s := site3378(t, "acc3387-", map[string]string{"index.html": "<h1>One</h1>"})
	got := s.ok3378(t, s.key, http.MethodPost, "/access/share", map[string]any{
		"emails": []string{emailPeer2604, "nobody"}, "personas": []string{personaAnalyst2604}, "level": "view", "environments": []string{"dev"},
	})
	items := asList(got["items"])
	peer, wrong, persona := find3378(items, "id", emailPeer2604), find3378(items, "id", "nobody"), find3378(items, "id", personaAnalyst2604)
	if peer["ok"] != true || persona["ok"] != true || wrong["ok"] == true || asString(wrong["error"]) == "" {
		t.Fatalf("how each went: %v", got["_raw"])
	}
	s.ok3378(t, keyPeer2604, http.MethodGet, "/facts", nil)
	undone3378(t, s.key, got)
	s.hidden3378(t, "/facts")
}

func TestIssue3387_OneMoreEnvironmentIsAddedToWhatAPersonHas(t *testing.T) {
	s := site3378(t, "acc3387-", map[string]string{"index.html": "<h1>One</h1>"})
	share := func(env string) map[string]any {
		return s.ok3378(t, s.key, http.MethodPost, "/access/share", map[string]any{"emails": []string{emailPeer2604}, "level": "view", "environments": []string{env}})
	}
	share("prod")
	if item := asList(share("dev")["items"])[0]; asJSON(item["environments"]) != `["dev","prod"]` {
		t.Errorf("after a second share: %v", item)
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = "p" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + "@example.com"
	}
	if said := s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodPost, "/access/share", map[string]any{"emails": many, "level": "view", "environments": []string{"dev"}}); said == "" {
		t.Error("fifty-one at once is refused without a sentence")
	}
}
