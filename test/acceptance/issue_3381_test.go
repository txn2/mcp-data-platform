//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3381: the Environments page says what each environment
// serves, how far it is behind and who can open it, and takes a change back.
//
// Wire forms: PUT .../environments/{name} and POST .../promote take JSON
// objects of strings; GET .../facts takes nothing.

func env3381(t *testing.T, s *site2604, key, name string) map[string]any {
	t.Helper()
	return find3378(asList(s.ok3378(t, key, http.MethodGet, "/facts", nil)["environments"]), "name", name)
}

func TestIssue3381_AnEnvironmentSaysHowFarBehindItIs(t *testing.T) {
	s := site3378(t, "acc3381-", map[string]string{"index.html": "<h1>One</h1>", "a.txt": "a"})
	s.promote(t, "dev", "prod")
	s.put3378(t, "Second", map[string]string{"index.html": "<h1>Two</h1>", "a.txt": "a"})
	prod := env3381(t, s, s.key, "prod")
	behind := asMap(prod["behind"])
	if behind["of"] != "dev" || asInt(behind["releases"]) != 1 || asInt(behind["files"]) != 1 {
		t.Errorf("prod is behind dev by one release and one file: %v", prod)
	}
	if asInt(asMap(prod["release"])["number"]) != 1 || asInt(asMap(prod["openers"])["people"]) == 0 {
		t.Errorf("what prod serves, and to whom: %v", prod)
	}
}

func TestIssue3381_APromoteIsTakenBack(t *testing.T) {
	s := site3378(t, "acc3381-", map[string]string{"index.html": "<h1>One</h1>"})
	s.setEnv(t, s.key, "stage", map[string]any{})
	s.promote(t, "dev", "stage")
	s.put3378(t, "Second", map[string]string{"index.html": "<h1>Two</h1>"})
	moved := s.ok3378(t, s.key, http.MethodPost, "/promote", map[string]any{"from": "dev", "to": "stage"})
	if got := asInt(asMap(env3381(t, s, s.key, "stage")["release"])["number"]); got != 2 {
		t.Fatalf("stage serves %d", got)
	}
	if status := undo3378(t, keyPeer2604, moved); status != http.StatusNotFound {
		t.Errorf("somebody else took it back: %d", status)
	}
	undone3378(t, s.key, moved)
	if got := asInt(asMap(env3381(t, s, s.key, "stage")["release"])["number"]); got != 1 {
		t.Errorf("after undo stage serves %d", got)
	}
}

func TestIssue3381_SomebodyWhoOpensOneEnvironmentIsToldOfNoOther(t *testing.T) {
	s := site3378(t, "acc3381-", map[string]string{"index.html": "<h1>One</h1>"})
	s.hidden3378(t, "/facts")
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	got := s.ok3378(t, keyPeer2604, http.MethodGet, "/facts", nil)
	envs := asList(got["environments"])
	if len(envs) != 1 || envs[0]["name"] != "prod" || envs[0]["behind"] != nil || envs[0]["openers"] != nil {
		t.Errorf("a viewer of prod reads %v", got["_raw"])
	}
}
