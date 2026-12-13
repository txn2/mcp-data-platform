//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/botcheck"
)

// Acceptance for #3031: a bot check challenge is issued for every environment
// of an application, not only its last. GET
// /environments/<env>/botcheck/challenge?endpoint=<name> answers a challenge
// for that environment, and its answer is accepted at
// /environments/<env>/endpoints/<name> and refused at another environment;
// /botcheck/challenge still answers the last. The solver script answers for
// an environment with answer(name, {environment}). An application site's
// own address serves /botcheck/solver.js and resolves /botcheck/challenge
// where its /endpoints/ run, signing a visitor in first when its environment
// is private.
//
// Wire forms: the challenge is a GET with endpoint in the query string; the
// answer is sent in the X-Bot-Check header with a JSON object body; the
// solver's options are a JavaScript object with environment and base;
// manage_application takes command, application, kind, part_id, note and
// environment as JSON strings. No parameter admits a second form.

// app3031 is an application with dev and prod whose one script part is an
// endpoint behind a bot check, released to dev and promoted to prod.
type app3031 struct {
	admin    *client
	name     string
	endpoint string
}

func newApp3031(t *testing.T) *app3031 {
	t.Helper()
	admin := connectFor(t, 5*time.Minute)
	a := &app3031{admin: admin, name: "acc3031-" + unique1579()}
	if status := admin.restJSON(http.MethodPost, "/api/v1/portal/applications", map[string]any{
		"name": a.name, "description": "Acceptance #3031", "environments": []string{"dev", "prod"},
	}); status != http.StatusOK {
		t.Fatalf("the portal created the application with %d", status)
	}
	t.Cleanup(func() { _, _ = admin.rest(http.MethodDelete, "/api/v1/portal/applications/"+a.name, http.NoBody) })
	a.endpoint = checkedEndpoint(t, admin, "acc-3031", putBotCheck(t, admin, issue2173Quick))
	admin.call("manage_script", map[string]any{"command": "get", "name": a.endpoint})
	addScriptPart2517(t, admin, a.name, a.endpoint)
	admin.application(map[string]any{"command": "release", "application": a.name, "note": "first"})
	admin.application(map[string]any{"command": "promote", "application": a.name, "environment": "dev"})
	return a
}

// challengeIn fetches a challenge from path and decodes it.
func challengeIn(t *testing.T, base, path string) botcheck.Challenge {
	t.Helper()
	got := endpointRequest(t, base, http.MethodGet, path, nil, "")
	if got.status != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, got.status, got.body)
	}
	var ch botcheck.Challenge
	if err := json.Unmarshal([]byte(got.body), &ch); err != nil {
		t.Fatalf("decoding the challenge: %v %s", err, got.body)
	}
	return ch
}

// postIn posts to the endpoint at env ("" the last) with answer.
func (a *app3031) postIn(t *testing.T, env, answer string) endpointResponse {
	t.Helper()
	path := "/endpoints/" + a.endpoint
	if env != "" {
		path = "/environments/" + env + path
	}
	return endpointRequest(t, a.admin.base, http.MethodPost, path,
		http.Header{"Content-Type": {"application/json"}, "X-Bot-Check": {answer}}, `{"email":"ann@example.com"}`)
}

func TestIssue3031_AChallengeIsIssuedForAnEarlierEnvironment(t *testing.T) {
	a := newApp3031(t)
	ch := challengeIn(t, a.admin.base, "/environments/dev/botcheck/challenge?endpoint="+a.endpoint)
	if got := a.postIn(t, "dev", solvePoW(ch.Token, ch.Difficulty)); got.status != http.StatusOK {
		t.Fatalf("dev's answer at dev: %d %s", got.status, got.body)
	}
}

func TestIssue3031_AnAnswerForOneEnvironmentIsRefusedAtAnother(t *testing.T) {
	a := newApp3031(t)
	dev := challengeIn(t, a.admin.base, "/environments/dev/botcheck/challenge?endpoint="+a.endpoint)
	if got := a.postIn(t, "", solvePoW(dev.Token, dev.Difficulty)); got.status != http.StatusForbidden {
		t.Fatalf("dev's answer at prod: want 403, got %d %s", got.status, got.body)
	}
	prod := challengeIn(t, a.admin.base, "/botcheck/challenge?endpoint="+a.endpoint)
	if got := a.postIn(t, "dev", solvePoW(prod.Token, prod.Difficulty)); got.status != http.StatusForbidden {
		t.Fatalf("prod's answer at dev: want 403, got %d %s", got.status, got.body)
	}
	prod = challengeIn(t, a.admin.base, "/botcheck/challenge?endpoint="+a.endpoint)
	if got := a.postIn(t, "", solvePoW(prod.Token, prod.Difficulty)); got.status != http.StatusOK {
		t.Fatalf("the last environment's own answer: %d %s", got.status, got.body)
	}
	if got := endpointRequest(t, a.admin.base, http.MethodGet, "/environments/qa/botcheck/challenge?endpoint="+a.endpoint, nil, ""); got.status != http.StatusNotFound {
		t.Fatalf("an environment the application lacks: want 404, got %d", got.status)
	}
}

func TestIssue3031_TheSolverAnswersForAnEnvironment(t *testing.T) {
	a := newApp3031(t)
	if _, err := exec.LookPath("node"); err != nil {
		t.Fatalf("node is needed to run the platform's solver script: %v", err)
	}
	script := endpointRequest(t, a.admin.base, http.MethodGet, "/botcheck/solver.js", nil, "")
	if script.status != http.StatusOK {
		t.Fatalf("GET /botcheck/solver.js: %d", script.status)
	}
	dir := t.TempDir()
	solver := filepath.Join(dir, "solver.js")
	runner := filepath.Join(dir, "run.js")
	page := `global.window = {};
require(process.argv[2]);
window.PlatformBotCheck.answer(process.argv[3], {environment: "dev", base: process.argv[4]}).then(a => process.stdout.write(a)).catch(e => { console.error(e); process.exit(1); });`
	if os.WriteFile(solver, []byte(script.body), 0o600) != nil || os.WriteFile(runner, []byte(page), 0o600) != nil {
		t.Fatal("writing the solver page")
	}
	out, err := exec.Command("node", runner, solver, a.endpoint, a.admin.base).Output() // #nosec G204 -- the suite's own temp files and the platform under test
	if err != nil {
		t.Fatalf("the solver script: %v", err)
	}
	if got := a.postIn(t, "dev", string(out)); got.status != http.StatusOK {
		t.Fatalf("the solver's dev answer at dev: %d %s", got.status, got.body)
	}
}

func TestIssue3031_ASiteAddressResolvesWhereItsEndpointsRun(t *testing.T) {
	a := newApp3031(t)
	s := newSite2604(t, keyAdmin2604, "acc3031site-")
	s.publish(t, keyAdmin2604, "v1")
	a.admin.call("manage_application", map[string]any{"command": "add_part", "application": a.name, "kind": "site", "part_id": s.name + "/dev", "release_mode": "coupled"})
	// dev is private: a visitor is sent to sign in before the solver or a
	// challenge is served, never told the endpoint does not exist.
	for _, path := range []string{"/botcheck/solver.js", "/botcheck/challenge?endpoint=" + a.endpoint} {
		got := onHost(t, s.host("dev"), http.MethodGet, path, nil, "")
		if got.status < 300 || got.status > 399 || got.header.Get("Location") == "" {
			t.Fatalf("anonymous %s on a private site address: want the sign-in redirect, got %d %s", path, got.status, got.body)
		}
	}
}
