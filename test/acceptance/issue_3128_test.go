//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3128: manage_project update_page writes a project page's
// next version, the brief when no page is named, from a whole body or from
// anchored edits, refuses a stale base_version and a person who cannot add
// pages, and the portal's project Knowledge tab (the route it reads,
// GET /api/v1/portal/projects/{id}/knowledge/{page}) shows the new version and
// who wrote it.
//
// Wire forms: command, project, page and body are strings, one form each;
// base_version is an integer, sent as a JSON number; edits is an array of
// objects (find/replace), the only form its schema admits. Each criterion
// sends literal tools/call params through the real client.

// issue3128Page reads a page through manage_project.
func issue3128Page(c *client, project, page string) map[string]any {
	args := map[string]any{"command": "read_page", "project": project}
	if page != "" {
		args["page"] = page
	}
	return c.call("manage_project", args)
}

// TestIssue3128_UpdatePageReplacesTheBrief is the first criterion: project
// and body only replace the brief; read_page answers the new text and version.
func TestIssue3128_UpdatePageReplacesTheBrief(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	id := project2892(t, owner, "Update page", "")
	before := issue3128Page(owner, id, "")
	body := "## Goal\n\nShip the booking flow by March."
	out := owner.call("manage_project", map[string]any{"command": "update_page", "project": id, "body": body})
	if out["body"] != body || number(t, out, "version") != number(t, before, "version")+1 {
		t.Fatalf("update_page answered %v; want the new body at the next version", out)
	}
	after := issue3128Page(owner, id, "")
	if after["body"] != body || after["id"] != before["id"] {
		t.Errorf("read_page after the update: %v", after)
	}
}

// TestIssue3128_EditsChangeOnlyTheAnchoredText is the second criterion, with
// the third: a page by id with edits changes only the anchored text; the same
// edit against the old base_version is refused and writes nothing; the portal
// Knowledge route shows the version and who wrote it.
func TestIssue3128_EditsChangeOnlyTheAnchoredText(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	id := project2892(t, owner, "Update page edits", "")
	added := owner.call("manage_project", map[string]any{
		"command": "add_page", "project": id, "title": "Decisions",
		"body": "## Hosting\n\nWe host on the platform's sites.\n\n## Data\n\nOrders stay in Postgres.",
	})
	page := asString(added["page_id"])
	read := issue3128Page(owner, id, page)
	base := number(t, read, "version")

	out := owner.call("manage_project", map[string]any{
		"command": "update_page", "project": id, "page": page, "base_version": base,
		"edits": []map[string]any{{"find": "Orders stay in Postgres.", "replace": "Orders move to the lake in Q3."}},
	})
	want := "## Hosting\n\nWe host on the platform's sites.\n\n## Data\n\nOrders move to the lake in Q3."
	if out["body"] != want {
		t.Fatalf("the edit changed more or less than its anchor: %q", out["body"])
	}

	res, text, err := owner.callRaw("manage_project", map[string]any{
		"command": "update_page", "project": id, "page": page, "base_version": base, "body": "stale overwrite",
	})
	if err != nil || !res.IsError || !strings.Contains(text, "base_version") {
		t.Fatalf("a stale base_version was not refused naming it: %v %s", err, text)
	}
	if got := issue3128Page(owner, id, page); got["body"] != want || number(t, got, "version") != base+1 {
		t.Errorf("a refused update wrote the page: %v", got)
	}

	status, portal := owner.rest(http.MethodGet, "/api/v1/portal/projects/"+id+"/knowledge/"+page, nil)
	if status != http.StatusOK {
		t.Fatalf("the Knowledge tab's read answered %d", status)
	}
	if number(t, portal, "version") != base+1 || asString(portal["updated_by"]) != "asset.owner@example.com" {
		t.Errorf("the Knowledge tab does not show the new version and who wrote it: %v", portal)
	}
}

// TestIssue3128_APersonWhoCannotAddPagesIsRefused is the fourth criterion: a
// Viewer, who cannot add pages, cannot update one either.
func TestIssue3128_APersonWhoCannotAddPagesIsRefused(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	id := project2892(t, owner, "Update page viewer", "")
	owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "viewer"})
	before := issue3128Page(owner, id, "")

	text := refused2892(t, peer, map[string]any{"command": "update_page", "project": id, "body": "a viewer's brief"})
	if !strings.Contains(text, "Member or Lead") {
		t.Errorf("the refusal does not say who may edit: %s", text)
	}
	if after := issue3128Page(owner, id, ""); after["body"] != before["body"] || number(t, after, "version") != number(t, before, "version") {
		t.Errorf("a refused update wrote the brief: %v", after)
	}
}
