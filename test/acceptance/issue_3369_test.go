//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3369 and #3375: before a release, the page shows what it would
// take along; a release sent by the page reports its steps; the releases are a
// list that is searched and filtered; and a save over somebody else's is refused.
//
// Wire forms: GET .../next-release takes no parameter; GET .../releases/list takes q,
// f.<name> and sort; POST .../release takes note as a string, with "Prefer:
// respond-async"; PATCH .../applications/{app} takes description as a string, with
// If-Match.

func TestIssue3369_TheNextReleaseIsShownAndReportsItsSteps(t *testing.T) {
	admin := connect(t)
	s := newShop2539(t, admin, "next3369")
	migration2539(admin, conn2539, s.schema, 2, "ALTER TABLE t ADD COLUMN note text", "ALTER TABLE t DROP COLUMN note")
	base := "/api/v1/portal/applications/" + s.app
	next := admin.got(base + "/next-release")
	if named := rows(t, next, "migrations"); number2588(next["number"]) != 2 || len(named) != 1 || number2588(named[0]["version"]) != 2 {
		t.Fatalf("the next release: %s", asJSON(next))
	}
	job := background3368(t, admin, base+"/release", map[string]any{"note": "with notes 3369"})
	if job["status"] != "done" || number2588(asMap(asMap(job["answer"])["body"])["number"]) != 2 {
		t.Fatalf("the release: %s", asJSON(job))
	}
	if last := asMap(admin.got(base + "/job")["job"]); last["id"] != job["id"] {
		t.Errorf("the page opened again does not find the release: %v", last)
	}

	// #3375: the list.
	out := admin.got(base + "/releases/list?q=3369&f.action=release&f.released=1h&sort=-number")
	items := rows(t, out, "items")
	if number2588(out["all"]) != 2 || len(items) != 1 || number2588(items[0]["number"]) != 2 {
		t.Errorf("the releases found: %s", asJSON(out))
	}
}

func TestIssue3369_ASaveOverSomebodyElsesIsRefused(t *testing.T) {
	c, admin := connect(t), connect(t)
	base := "/api/v1/portal/applications/" + app2539(t, c, admin, "save3369")
	opened := asString(asMap(c.got(base)["application"])["version"])
	status, saved := c.based(http.MethodPatch, base, opened, map[string]any{"description": "first"})
	if status != http.StatusOK || asString(saved["version"]) == "" || saved["version"] == opened {
		t.Fatalf("the first save: %d %v", status, saved)
	}
	status, out := admin.based(http.MethodPatch, base, opened, map[string]any{"description": "second"})
	if status != http.StatusConflict || out["type"] != "urn:mcp-data-platform:problem:changed-since" || asString(out["changed_by"]) == "" {
		t.Errorf("the save over it: %d %v", status, out)
	}
	if status, out := admin.based(http.MethodPatch, base, asString(saved["version"]), map[string]any{"description": "second"}); status != http.StatusOK {
		t.Errorf("the save with the version it was answered: %d %v", status, out)
	}
}
