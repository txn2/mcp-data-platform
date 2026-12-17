//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/botcheck"
)

// Acceptance for #3125: an application's page origin, <application>.<pages
// domain>, serves /botcheck/solver.js and /botcheck/challenge for the
// endpoints it serves, as its site environments' addresses do. The threat
// model: a challenge is work tied to one endpoint, so the origin refuses one
// asked for an endpoint of another application, and a page there can never
// mint work for another's endpoints.
//
// Wire forms: the solver and the challenge are GETs, the challenge with
// endpoint in the query string; the answer is sent in the X-Bot-Check header
// with a JSON object body; manage_application takes command, application,
// kind, part_id, release_mode and environment as strings. No parameter admits
// a second form.

// origin3125 is an application's page origin.
func origin3125(a *app3031) string { return a.name + "." + pagesDomain2517 }

// challengeOn3125 asks host for a challenge for endpoint.
func challengeOn3125(t *testing.T, host, endpoint string) (pageResponse, botcheck.Challenge) {
	t.Helper()
	got := onHost(t, host, http.MethodGet, "/botcheck/challenge?endpoint="+endpoint, nil, "")
	var ch botcheck.Challenge
	if got.status == http.StatusOK {
		if err := json.Unmarshal([]byte(got.body), &ch); err != nil || ch.Token == "" {
			t.Fatalf("the challenge on %s is not one: %v %s", host, err, got.body)
		}
	}
	return got, ch
}

// TestIssue3125_TheSolverIsServedOnTheApplicationsOrigin: GET /botcheck/solver.js
// there answers 200 with the platform's own solver.
func TestIssue3125_TheSolverIsServedOnTheApplicationsOrigin(t *testing.T) {
	a := newApp3031(t)
	got := onHost(t, origin3125(a), http.MethodGet, "/botcheck/solver.js", nil, "")
	platform := endpointRequest(t, a.admin.base, http.MethodGet, "/botcheck/solver.js", nil, "")
	if got.status != http.StatusOK || !strings.Contains(got.header.Get("Content-Type"), "javascript") {
		t.Fatalf("the solver on the application's origin: %d %s", got.status, got.header.Get("Content-Type"))
	}
	if got.body != platform.body || !strings.Contains(got.body, "PlatformBotCheck") {
		t.Errorf("the origin's solver is not the platform's (%d bytes, the platform's %d)", len(got.body), len(platform.body))
	}
}

// TestIssue3125_AFormOnTheOriginPassesTheCheck: a challenge from the origin,
// solved, is accepted by the endpoint at the origin and its script runs.
func TestIssue3125_AFormOnTheOriginPassesTheCheck(t *testing.T) {
	a := newApp3031(t)
	host := origin3125(a)
	got, ch := challengeOn3125(t, host, a.endpoint)
	if got.status != http.StatusOK {
		t.Fatalf("a challenge for the origin's own endpoint: %d %s", got.status, got.body)
	}
	sent := onHost(t, host, http.MethodPost, "/endpoints/"+a.endpoint, map[string]string{
		"Content-Type": "application/json", "X-Bot-Check": solvePoW(ch.Token, ch.Difficulty),
	}, `{"email":"ann@example.com"}`)
	if sent.status != http.StatusOK {
		t.Fatalf("the solved submission on the origin: %d %s", sent.status, sent.body)
	}
	unsolved := onHost(t, host, http.MethodPost, "/endpoints/"+a.endpoint, map[string]string{"Content-Type": "application/json"}, `{"email":"ann@example.com"}`)
	if unsolved.status == http.StatusOK {
		t.Errorf("a submission with no answer went through: %s", unsolved.body)
	}
}

// TestIssue3125_AnotherApplicationsEndpointIsRefused: the origin mints no
// challenge for an endpoint it does not serve, and the other application's
// own origin still does.
func TestIssue3125_AnotherApplicationsEndpointIsRefused(t *testing.T) {
	a, other := newApp3031(t), newApp3031(t)
	if got, _ := challengeOn3125(t, origin3125(a), other.endpoint); got.status == http.StatusOK || strings.Contains(got.body, "token") {
		t.Errorf("a challenge for another application's endpoint: %d %s", got.status, got.body)
	}
	if got, _ := challengeOn3125(t, origin3125(other), other.endpoint); got.status != http.StatusOK {
		t.Errorf("the other application's own origin: %d %s", got.status, got.body)
	}
}

// TestIssue3125_TheSiteAddressKeepsAnsweringBoth: an application site's
// environment address still answers both routes (signing a visitor in first
// on a private environment, never a 404).
func TestIssue3125_TheSiteAddressKeepsAnsweringBoth(t *testing.T) {
	a := newApp3031(t)
	s := newSite2604(t, keyAdmin2604, "acc3125site-")
	s.publish(t, keyAdmin2604, "v1")
	a.admin.call("manage_application", map[string]any{"command": "add_part", "application": a.name, "kind": "site", "part_id": s.name + "/dev", "release_mode": "coupled"})
	for _, path := range []string{"/botcheck/solver.js", "/botcheck/challenge?endpoint=" + a.endpoint} {
		if got := onHost(t, s.host("dev"), http.MethodGet, path, nil, ""); got.status == http.StatusNotFound {
			t.Errorf("%s on the site's address: 404", path)
		}
	}
}
