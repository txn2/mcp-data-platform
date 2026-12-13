//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3023: the CMS guide lines up a CMS's environments, and a
// site environment of an application's part site that the application lacks
// is warned on in manage_site get, set_environment and the portal's site page,
// until the application has it; a site that is no part never is.
//
// Wire forms: fetch takes reference and purpose as JSON strings; manage_site
// takes command, site, environment and after as JSON strings;
// manage_application takes command, application, environment, kind, part_id
// and release_mode as JSON strings; the portal routes POST
// /api/v1/portal/applications (a JSON object with environments as a list of
// strings) and GET /api/v1/portal/sites/{site}. No parameter this change
// touches admits a second form.

// Criterion 1: the guide shows the environment layout.
func TestIssue3023_TheCMSGuideLinesUpTheEnvironments(t *testing.T) {
	c := connect(t)
	raw := asJSON(c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-building-a-cms", "purpose": "Acceptance #3023: how a CMS lines up its environments."}))
	for _, want := range []string{
		"How the environments line up",
		"The editor site has exactly the environments of its application",
		"Each application environment writes its own content folder",
		"Content is written, never promoted",
		"Templates must work with an empty collection",
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("the guide lacks %q", want)
		}
	}
}

// cmsSite3023 is an application with dev and prod and a site whose dev and
// prod are parts of it.
func cmsSite3023(t *testing.T) (admin *client, app string, s *site2604) {
	t.Helper()
	admin = connectFor(t, 4*time.Minute)
	app = "acc3023-" + unique1579()
	if status := admin.restJSON(http.MethodPost, "/api/v1/portal/applications", map[string]any{
		"name": app, "description": "Acceptance #3023", "environments": []string{"dev", "prod"},
	}); status != http.StatusOK {
		t.Fatalf("creating the application answered %d", status)
	}
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": app})
	})
	s = newSite2604(t, keyAdmin2604, "acc3023-ed-")
	s.publish(t, keyAdmin2604, "one")
	s.promote(t, "dev", "prod")
	for _, env := range []string{"dev", "prod"} {
		admin.application(map[string]any{"command": "add_part", "application": app, "kind": "site", "part_id": s.name + "/" + env, "release_mode": "coupled"})
	}
	return admin, app, s
}

// warnings3023 is each environment's warning in a result naming the site.
func warnings3023(got map[string]any) map[string]string {
	if inner, ok := got["site"].(map[string]any); ok {
		got = inner
	}
	out := map[string]string{}
	for _, e := range asList2955(got["environments"]) {
		if w, _ := e["warning"].(string); w != "" {
			name, _ := e["name"].(string)
			out[name] = w
		}
	}
	return out
}

// Criteria 2, 3 and 4: adding stage to the part site warns, naming stage and
// the application, in set_environment, get and the portal's site page; adding
// stage to the application clears it.
func TestIssue3023_AnEnvironmentTheApplicationLacksIsWarnedOn(t *testing.T) {
	admin, app, s := cmsSite3023(t)

	set := admin.call("manage_site", map[string]any{"command": "set_environment", "site": s.name, "environment": "stage", "after": "dev"})
	w := warnings3023(set)["stage"]
	if !strings.Contains(w, "stage") || !strings.Contains(w, app) || !strings.Contains(w, "404") {
		t.Errorf("set_environment's warning on stage: %q (all: %v)", w, warnings3023(set))
	}
	if len(warnings3023(set)) != 1 {
		t.Errorf("only stage is warned on: %v", warnings3023(set))
	}
	got := admin.call("manage_site", map[string]any{"command": "get", "site": s.name})
	if w := warnings3023(got)["stage"]; !strings.Contains(w, app) {
		t.Errorf("get does not repeat the warning: %v", warnings3023(got))
	}
	status, view := s.rest(t, keyAdmin2604, http.MethodGet, "", nil)
	want2559(t, "reading the site", status, http.StatusOK, view)
	if w := warnings3023(view)["stage"]; !strings.Contains(w, "has no environment named stage") {
		t.Errorf("the portal's site page does not mark stage: %v", warnings3023(view))
	}

	admin.application(map[string]any{"command": "add_environment", "application": app, "environment": "stage", "after": "dev"})
	got = admin.call("manage_site", map[string]any{"command": "get", "site": s.name})
	if ws := warnings3023(got); len(ws) != 0 {
		t.Errorf("adding stage to the application left %v", ws)
	}
	_, view = s.rest(t, keyAdmin2604, http.MethodGet, "", nil)
	if ws := warnings3023(view); len(ws) != 0 {
		t.Errorf("the portal still marks %v", ws)
	}
}

// Criterion 5: a site that is no application's part never shows the warning.
func TestIssue3023_ASiteThatIsNoPartIsNeverWarnedOn(t *testing.T) {
	admin := connect(t)
	s := newSite2604(t, keyAdmin2604, "acc3023-plain-")
	set := admin.call("manage_site", map[string]any{"command": "set_environment", "site": s.name, "environment": "stage", "after": "dev"})
	if ws := warnings3023(set); len(ws) != 0 {
		t.Errorf("set_environment warned on a site that is no part: %v", ws)
	}
	if ws := warnings3023(admin.call("manage_site", map[string]any{"command": "get", "site": s.name})); len(ws) != 0 {
		t.Errorf("get warned on a site that is no part: %v", ws)
	}
	_, view := s.rest(t, keyAdmin2604, http.MethodGet, "", nil)
	if ws := warnings3023(view); len(ws) != 0 {
		t.Errorf("the portal warned on a site that is no part: %v", ws)
	}
}
