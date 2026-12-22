//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2938: one setting, who_may_release, on a site's and an
// application's environments says whether an agent or a script may release
// into it; only released versions run is its own switch on an application
// environment.
//
// Wire forms: manage_site and manage_application take command, site,
// application, environment, after and who_may_release as JSON strings and
// released_only as a JSON boolean; PUT .../sites/{site}/environments/{name}
// and PATCH .../applications/{app}/environments/{name} take the same names in
// a JSON object, who_may_release a string and released_only a boolean.

func TestIssue2938_OneSettingSaysWhoReleasesIntoASiteEnvironment(t *testing.T) {
	s := readyToPromote2643(t)
	agent := connectAs(t, keyAdmin2604)
	promote := map[string]any{"command": "promote", "site": s.name, "from": "dev", "to": "prod"}

	// People is what an environment starts with, and an agent may set it.
	_, got := s.rest(t, keyAdmin2604, http.MethodGet, "", nil)
	if !strings.Contains(asJSON(got), `"who_may_release":"people"`) {
		t.Errorf("a new site's prod is not for people: %s", asJSON(got))
	}
	if res, text, _ := agent.callRaw("manage_site", promote); !res.IsError || !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Fatalf("an agent's promote into prod: %s", text)
	}
	s.setEnv(t, keyAdmin2604, "prod", map[string]any{"who_may_release": "anyone"})
	if done := agent.call("manage_site", promote); done["status"] != "promoted" {
		t.Fatalf("an agent's promote into an environment anyone releases into: %v", done)
	}
	agent.call("manage_site", map[string]any{"command": "set_environment", "site": s.name, "environment": "prod", "who_may_release": "people"})
	if res, text, _ := agent.callRaw("manage_site", map[string]any{"command": "set_environment", "site": s.name, "environment": "prod", "who_may_release": "anyone"}); !res.IsError {
		t.Errorf("an agent opened the environment to agents: %s", text)
	}
	if status, got := s.rest(t, keyAdmin2604, http.MethodPut, "/environments/prod", map[string]any{"who_may_release": "nobody"}); status != http.StatusUnprocessableEntity && status != http.StatusBadRequest {
		t.Errorf("a value the setting lacks: %d %v", status, got["_raw"])
	}
}

// The setting a deployment had before is turned off, never on.
func TestIssue2938_RequiresApprovalIsOnlyTurnedOff(t *testing.T) {
	s := readyToPromote2643(t)
	sendsToApprovals2938(t, s.name, "prod")
	s.setEnv(t, keyAdmin2604, "stage", map[string]any{})
	status, got := s.rest(t, keyAdmin2604, http.MethodPut, "/environments/stage", map[string]any{"requires_approval": true})
	if status < http.StatusBadRequest {
		t.Errorf("stage took requires_approval: %d %v", status, got["_raw"])
	}
	s.setEnv(t, keyAdmin2604, "prod", map[string]any{"requires_approval": false})
	if status, got = s.rest(t, keyAdmin2604, http.MethodDelete, "/environments/stage", nil); status != http.StatusOK {
		t.Fatalf("removing stage: %d %v", status, got["_raw"])
	}
	status, got = s.rest(t, keyAdmin2604, http.MethodPost, "/promote", map[string]any{"from": "dev", "to": "prod"})
	if status != http.StatusOK || got["status"] != "promoted" {
		t.Errorf("a person's promote with it off: %d %v", status, got["_raw"])
	}
}

// The two application settings are apart: people alone releasing leaves an
// agent's promote waiting on a person, and released versions alone lets an
// agent release. A part saved after prod's first pin runs there once a release
// holds it, whichever setting is on (#3244).
func TestIssue2938_ReleasedOnlyIsItsOwnSwitch(t *testing.T) {
	a := newApp2696(t)
	path := "/api/v1/portal/applications/" + a.name + "/environments/prod"
	set := func(body map[string]any) {
		t.Helper()
		if status, got := a.admin.rest(http.MethodPatch, path, jsonBody(t, body)); status != http.StatusOK {
			t.Fatalf("PATCH %v: %d %v", body, status, got)
		}
	}
	a.admin.application(map[string]any{"command": "release", "application": a.name})

	set(map[string]any{"who_may_release": "people"})
	if status, body := a.answer2696(t, "", ""); status != http.StatusNotFound {
		t.Errorf("prod, whose release does not hold the part yet, answered %d %s", status, body)
	}
	if refusal := a.admin.applicationRefused(map[string]any{"command": "promote", "application": a.name, "environment": "dev"}); !strings.Contains(refusal, "APPROVAL_REQUIRED") {
		t.Errorf("an agent's promote into prod: %s", refusal)
	}

	set(map[string]any{"who_may_release": "anyone", "released_only": true})
	if status, body := a.answer2696(t, "", ""); status != http.StatusNotFound {
		t.Errorf("prod, released versions only and no release, answered %d %s", status, body)
	}
	a.admin.application(map[string]any{"command": "promote", "application": a.name, "environment": "dev"})
	a.wants2696(t, "", `"v":1`)
	a.edit2696(t, 2)
	a.wants2696(t, "", `"v":1`)
	if refusal := a.admin.applicationRefused(map[string]any{"command": "set_environment", "application": a.name, "environment": "prod"}); !strings.Contains(refusal, "who_may_release") {
		t.Errorf("a change naming neither setting: %s", refusal)
	}
	set(map[string]any{"released_only": false})
	a.admin.application(map[string]any{"command": "set_environment", "application": a.name, "environment": "prod", "released_only": true})

	if status, _ := connectAs(t, devPeerAPIKey).rest(http.MethodPatch, path, jsonBody(t, map[string]any{"who_may_release": "anyone"})); status < http.StatusBadRequest {
		t.Errorf("someone who is no administrator changed it: %d", status)
	}
}
