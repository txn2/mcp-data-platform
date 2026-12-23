//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3550: Vacuum full, Repair selected, Roll back, deleting a
// feedback thread and removing access to a site each ask one question naming
// what is affected, and do nothing until it is answered. The questions, and
// that one click or Cancel sends nothing, are the vitest cases of
// AppDBOperateCards.test.tsx, reconcile.test.tsx,
// ApplicationEnvironments.test.tsx, DeleteThreadDialog.test.tsx,
// SiteRemovals.test.tsx and SiteTeams.test.tsx. These criteria hold each
// action to what its question says it will do; Repair's are #2136's.
//
// Wire forms: POST /api/v1/portal/applications/{app}/environments/{env}/rollback
// takes a JSON object of to_release, a number; POST
// /api/v1/admin/connection-instances/appdb/{name}/maintenance takes command
// and table strings; DELETE /api/v1/portal/threads/{id} takes no body; PUT
// /api/v1/portal/sites/{name}/access takes email, level and environments;
// DELETE takes email in the query.

// TestIssue3550_ARollbackGoesToTheReleaseTheQuestionNamed: the portal names the
// release and sends it, so an environment that has moved since goes to the
// release that was read, and not to the one before where it now is.
func TestIssue3550_ARollbackGoesToTheReleaseTheQuestionNamed(t *testing.T) {
	a := newApp2696(t)
	for i, note := range []string{"first", "second", "third"} {
		if i > 0 {
			a.edit2696(t, i+1)
		}
		a.admin.application(map[string]any{"command": "release", "application": a.name, "note": note})
	}
	path := "/api/v1/portal/applications/" + a.name + "/environments/dev/rollback"
	// Asked while dev ran release 2; release 3 landed before the answer.
	if status, out := a.admin.rest(http.MethodPost, path, jsonBody(t, map[string]any{"to_release": 1})); status != http.StatusOK || out["number"] != float64(1) {
		t.Fatalf("rolling dev back to release 1: %d %v", status, out)
	}
	a.wants2696(t, "dev", `"v":1`)
}

// TestIssue3550_VacuumFullRunsOnTheTableNamed: the command the question names
// runs on that table, and never without one.
func TestIssue3550_VacuumFullRunsOnTheTableNamed(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	conn := appdbConn(t, admin, "acc-3550", "orders_app", "orders_secret")
	schema := "acc3550_" + unique1579()
	migrate(t, admin, conn, schema, "CREATE TABLE items (id bigint PRIMARY KEY)")
	status, out := maintain(t, admin, conn, map[string]any{"command": "vacuum_full", "table": schema + ".items"})
	if statement := asString(out["statement"]); status != http.StatusOK || !strings.Contains(statement, "FULL") || !strings.Contains(statement, "items") {
		t.Errorf("vacuum_full on the table: %d %v", status, out)
	}
	if status, out := maintain(t, admin, conn, map[string]any{"command": "vacuum_full"}); succeeded(status) {
		t.Errorf("vacuum_full with no table ran: %v", out)
	}
}

// TestIssue3550_ADeletedThreadIsGoneForEveryone: the question says it cannot be
// undone and is deleted for everyone.
func TestIssue3550_ADeletedThreadIsGoneForEveryone(t *testing.T) {
	owner, admin := connectAs(t, devOwnerAPIKey), connect(t)
	asset, _ := saveReport(t, owner, "3550")
	status, thread := owner.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "question", "target_type": "asset", "asset_id": asset, "body": "The total is wrong for March",
	}))
	path := "/api/v1/portal/threads/" + asString(thread["id"])
	if status != http.StatusCreated {
		t.Fatalf("opening a thread: %d %v", status, thread)
	}
	if status, out := owner.rest(http.MethodDelete, path, http.NoBody); !succeeded(status) {
		t.Fatalf("deleting it: %d %v", status, out)
	}
	for who, c := range map[string]*client{"its author": owner, "an administrator": admin} {
		if status, _ := c.rest(http.MethodGet, path, http.NoBody); status != http.StatusNotFound {
			t.Errorf("%s still opens the deleted thread: %d", who, status)
		}
	}
}

// TestIssue3550_ARemovedPersonNoLongerOpensTheSite: what the question says a
// removed person loses, they lose.
func TestIssue3550_ARemovedPersonNoLongerOpensTheSite(t *testing.T) {
	owner, peer := connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	site := newSite2604(t, keyOwner2892, "acc3550-")
	owner.call("manage_site", map[string]any{
		"command": "publish", "site": site.name, "note": "first page",
		"files": []map[string]any{{"path": "index.html", "content": "<h1>owner</h1>"}},
	})
	status, out := owner.rest(http.MethodPut, site.path("/access"), jsonBody(t, map[string]any{"email": emailPeer2892, "level": "view", "environments": []string{"dev"}}))
	if !succeeded(status) || !opens2910(t, peer, site.name) {
		t.Fatalf("sharing dev with a person: %d %v", status, out)
	}
	if status, out := owner.rest(http.MethodDelete, site.path("/access?email="+emailPeer2892), http.NoBody); !succeeded(status) {
		t.Fatalf("removing them: %d %v", status, out)
	}
	if opens2910(t, peer, site.name) {
		t.Error("a removed person still opens dev")
	}
}
