//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3707: promoting a site whose application is behind in the
// environment it goes to says so in the sheet, in both answers and in the
// request an approver reads; the environment's card says it until the
// application is promoted, and nothing is said where nothing is behind.
//
// Wire forms: manage_site promote takes site, from and to as strings;
// manage_application takes strings; the portal's promote takes from, to and
// reason as strings.

// playwright3706 runs one browser case of ui/e2e/<suite> against the stack.
func playwright3706(t *testing.T, suite, title string, extra ...string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/"+suite+"/playwright.config.ts", "--grep", regexp.QuoteMeta(title)+"$") // #nosec G204 -- the suite's own cases
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "PORTAL_BASE_URL="+baseURL(), "PORTAL_API_KEY="+devAPIKey()), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", title, err)
	}
}

// rendererPort3706 is where the stack's renderer listens.
func rendererPort3706() string {
	if v := os.Getenv("DEV_RENDERER_PORT"); v != "" {
		return v
	}
	return "9222"
}

// lagging3707 is an application released to dev alone, with one migration, and a
// site whose dev and prod are parts of it.
type lagging3707 struct {
	admin               *client
	app, ep, schema, id string
	site                *site2604
}

func newLagging3707(t *testing.T, prefix string) *lagging3707 {
	t.Helper()
	l := &lagging3707{admin: connectFor(t, 10*time.Minute), app: prefix + "app-" + unique1579(), schema: schema2539(t, "v3707"), ep: endpointName("acc-3707")}
	l.admin.restJSON(http.MethodPost, "/api/v1/portal/applications", map[string]any{"name": l.app, "description": "Acceptance #3707", "environments": []string{"dev", "prod"}})
	t.Cleanup(func() {
		_, _, _ = l.admin.callRaw("manage_application", map[string]any{"command": "delete", "application": l.app})
	})
	t.Cleanup(func() { targetPSQL(t, "DROP SCHEMA IF EXISTS "+l.schema+"_dev CASCADE") })
	addSchema2539(l.admin, l.app, conn2539, l.schema)
	migration2539(l.admin, conn2539, l.schema, 1, "CREATE TABLE surveys (id int)", "DROP TABLE surveys")
	id := saveEndpointScript(t, l.admin, l.ep, stub2709, sample2696)
	bindEndpoint(t, l.admin, l.ep, "", map[string]any{"endpoint": l.ep, "methods": []string{"GET"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"}})
	l.admin.application(map[string]any{"command": "add_part", "application": l.app, "kind": "script", "part_id": id})
	l.release(t, "tables")
	l.admin.saveEdit(map[string]any{"command": "update", "name": l.ep, "source": reads3707 + draftMain(sample2696)}, nil)
	l.release(t, "reads the table")
	l.id = asString(asMap(get2539(l.admin, l.app)["application"])["id"])
	l.site = newSite2604(t, keyAdmin2604, prefix)
	for _, env := range []string{"dev", "prod"} {
		l.admin.application(map[string]any{"command": "add_part", "application": l.app, "kind": "site", "part_id": l.site.name + "/" + env})
	}
	l.site.publish(t, l.site.key, "one")
	return l
}

func (l *lagging3707) release(t *testing.T, note string) {
	t.Helper()
	l.admin.application(map[string]any{"command": "release", "application": l.app, "note": note})
}

// reads3707 is an endpoint that reads the migration's table.
const reads3707 = `def handle(req):
    """Counts the surveys."""
    out = platform.query("SELECT count(*) AS n FROM surveys", connection = "orders")
    return {"json": {"env": platform.environment(), "rows": out["rows"]}}
`

// env is one environment of the site as its page reads it.
func (l *lagging3707) env(t *testing.T, name string) map[string]any {
	t.Helper()
	_, got := l.site.rest(t, l.site.key, http.MethodGet, "", nil)
	for _, e := range asSlice3707(got["environments"]) {
		if asMap(e)["name"] == name {
			return asMap(e)
		}
	}
	t.Fatalf("the site has no %s: %v", name, got["_raw"])
	return nil
}

func asSlice3707(v any) []any { out, _ := v.([]any); return out }

// says3707 fails unless text holds every part.
func says3707(t *testing.T, where string, text any, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(asString(text), p) {
			t.Errorf("%s says %q, without %q", where, text, p)
		}
	}
}

// TestIssue3707_AnApplicationThatWasNeverReleasedThere: the sheet, the portal's
// answer, the request an approver reads, the tool's answer and the card.
func TestIssue3707_AnApplicationThatWasNeverReleasedThere(t *testing.T) {
	l := newLagging3707(t, "acc3707-never-")
	want := []string{l.app + " has no release in prod", "dev runs release 2", "Migration 1 is not applied in prod"}
	says3707(t, "the sheet's data", l.env(t, "prod")["promote_warning"], want...)
	if w := l.env(t, "prod")["warning"]; w != nil {
		t.Errorf("prod serves nothing yet and its card warns: %v", w)
	}
	playwright3706(t, "site-preview", "the promote sheet says the application is behind", "SITE_NAME="+l.site.name, "SITE_SAYS="+want[0])

	status, got := l.site.rest(t, l.site.key, http.MethodPost, "/promote", map[string]any{"from": "dev", "to": "prod", "reason": "acceptance"})
	want2559(t, "promoting", status, http.StatusOK, got)
	says3707(t, "the portal's answer", got["warning"], want...)
	if got["status"] == "awaiting_approval" {
		id := asString(asMap(got["approval"])["id"])
		_, req := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/portal/approvals/"+id, nil)
		says3707(t, "the approval request", req["_raw"], want[0], want[2])
		approve2604(t, got)
		status, got = l.site.rest(t, l.site.key, http.MethodPost, "/promote", map[string]any{"from": "dev", "to": "prod", "reason": "acceptance"})
		want2559(t, "finishing the promote", status, http.StatusOK, got)
	}
	if got["status"] != "promoted" {
		t.Fatalf("the promote is still allowed: %v", got["_raw"])
	}
	says3707(t, "the card", l.env(t, "prod")["warning"], want...)
	playwright3706(t, "site-preview", "the card says the application is behind and leads to it", "SITE_NAME="+l.site.name, "SITE_SAYS="+want[0], "SITE_APPLICATION="+l.app)

	l.admin.application(map[string]any{"command": "promote", "application": l.app, "environment": "dev"})
	if e := l.env(t, "prod"); e["warning"] != nil || e["promote_warning"] != nil {
		t.Errorf("the application is promoted and prod still warns: %v, %v", e["warning"], e["promote_warning"])
	}
}

// TestIssue3707_AnApplicationAtAnOlderReleaseThere: what an agent is told.
func TestIssue3707_AnApplicationAtAnOlderReleaseThere(t *testing.T) {
	l := newLagging3707(t, "acc3707-older-")
	l.admin.application(map[string]any{"command": "promote", "application": l.app, "environment": "dev"})
	agentsMayPromote2643(t, l.site.name, "prod")
	out := l.admin.call("manage_site", map[string]any{"command": "promote", "site": l.site.name, "from": "dev", "to": "prod"})
	if out["warning"] != nil {
		t.Errorf("both run release 2 and the promote warns: %v", out["warning"])
	}
	migration2539(l.admin, conn2539, l.schema, 2, "ALTER TABLE surveys ADD COLUMN n int", "ALTER TABLE surveys DROP COLUMN n")
	l.release(t, "a column")
	if w := l.env(t, "prod")["warning"]; w != nil {
		t.Errorf("a release made in dev since the site was promoted warns on prod: %v", w)
	}
	l.site.publish(t, l.site.key, "two")
	out = l.admin.call("manage_site", map[string]any{"command": "promote", "site": l.site.name, "from": "dev", "to": "prod"})
	want := []string{fmt.Sprintf("%s runs release 2 in prod and release 3 in dev", l.app), "Migration 2 is not applied in prod"}
	says3707(t, "the tool's answer", out["warning"], want...)
	says3707(t, "the card", l.env(t, "prod")["warning"], want...)
	l.admin.application(map[string]any{"command": "promote", "application": l.app, "environment": "dev"})
	if w := l.env(t, "prod")["warning"]; w != nil {
		t.Errorf("the application is promoted and prod still warns: %v", w)
	}
}

// TestIssue3707_ASiteOfNoApplicationIsNotWarnedAbout: nothing is compared.
func TestIssue3707_ASiteOfNoApplicationIsNotWarnedAbout(t *testing.T) {
	s := newSite2604(t, keyAdmin2604, "acc3707-none-")
	s.publish(t, s.key, "one")
	agentsMayPromote2643(t, s.name, "prod")
	status, got := s.rest(t, s.key, http.MethodPost, "/promote", map[string]any{"from": "dev", "to": "prod"})
	want2559(t, "promoting", status, http.StatusOK, got)
	if got["warning"] != nil || strings.Contains(asString(got["_raw"]), "warning") {
		t.Errorf("a warning: %v", got["_raw"])
	}
}
