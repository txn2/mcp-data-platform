//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2910: a site linked to a project is opened to the project's
// team with one grant, which follows the team and goes with the link.
//
// Wire forms: manage_site grant and revoke take site, project and level as
// strings and environments as an array of strings, left out in one call and
// sent in another; manage_project takes command, project, email, role, kind
// and item as strings. PUT /api/v1/portal/sites/{site}/team-grants/{project}
// takes level as a string and environments as an array of strings in a JSON
// body; GET and DELETE take no body.

// teamSite2910 is a site the owner made, linked to a project the owner leads
// whose team names the peer as role.
func teamSite2910(t *testing.T, role string) (site *site2604, project string) {
	t.Helper()
	owner := connectAs(t, keyOwner2892)
	site = newSite2604(t, keyOwner2892, "acc2910-")
	project = project2892(t, owner, "Website", "")
	owner.call("manage_project", map[string]any{"command": "set_member", "project": project, "email": emailPeer2892, "role": role})
	owner.call("manage_project", map[string]any{"command": "link", "project": project, "kind": "site", "item": site.name})
	// A page in dev, which only the people a grant reaches read.
	owner.call("manage_site", map[string]any{
		"command": "publish", "site": site.name, "note": "first page",
		"files": []map[string]any{{"path": "index.html", "content": "<h1>owner</h1>"}},
	})
	return site, project
}

// opens reports whether c reads what the site serves in dev: a site's
// definition is open to everyone signed in, its pages only to the people a
// grant reaches (#2592).
func opens2910(t *testing.T, c *client, site string) bool {
	t.Helper()
	res, _, err := c.callRaw("manage_asset", map[string]any{"action": "get_content", "asset_id": "mcp:site:" + site + "/dev/index.html"})
	if err != nil {
		t.Fatal(err)
	}
	return !res.IsError
}

// publishes reports whether c publishes to the site's dev.
func publishes2910(t *testing.T, c *client, site string) bool {
	t.Helper()
	res, _, err := c.callRaw("manage_site", map[string]any{
		"command": "publish", "site": site, "note": "by the team",
		"files": []map[string]any{{"path": "index.html", "content": "<h1>team</h1>"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return !res.IsError
}

// TestIssue2910_AViewGrantOpensTheSiteToTheWholeTeam: before the grant the
// peer cannot open the site; after it they read it and change nothing; the
// grant can be narrowed to environments; revoke closes it.
func TestIssue2910_AViewGrantOpensTheSiteToTheWholeTeam(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	site, project := teamSite2910(t, "viewer")
	if opens2910(t, peer, site.name) {
		t.Fatalf("the peer opens the site before any grant")
	}

	got := owner.call("manage_site", map[string]any{"command": "grant", "site": site.name, "project": project})
	if got["level"] != "view" || got["project_id"] != project {
		t.Errorf("grant answered %v", got)
	}
	if !opens2910(t, peer, site.name) {
		t.Errorf("a Viewer on the team does not open the site after a view grant")
	}
	if publishes2910(t, peer, site.name) {
		t.Errorf("a view grant let the team publish")
	}

	narrowed := owner.call("manage_site", map[string]any{"command": "grant", "site": site.name, "project": project, "level": "view", "environments": []string{"dev", "dev"}})
	if text2892(narrowed["environments"]) != `["dev"]` {
		t.Errorf("environments = %v, want [dev]", narrowed["environments"])
	}
	listed := owner.call("manage_site", map[string]any{"command": "get", "site": site.name})
	if !strings.Contains(text2892(listed["team_grants"]), project) {
		t.Errorf("get does not list the team grant: %v", listed["team_grants"])
	}

	owner.call("manage_site", map[string]any{"command": "revoke", "site": site.name, "project": project})
	if opens2910(t, peer, site.name) {
		t.Errorf("the peer still opens the site after revoke")
	}
}

// TestIssue2910_ManageReachesNamedLeadsAndMembers: a manage grant lets a
// Member named by email publish; the same person as a Viewer only reads.
func TestIssue2910_ManageReachesNamedLeadsAndMembers(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	site, project := teamSite2910(t, "member")

	if _, text, _ := owner.callRaw("manage_site", map[string]any{"command": "grant", "site": site.name, "project": project, "level": "manage", "environments": []string{"dev"}}); !strings.Contains(text, "whole site") {
		t.Errorf("a manage grant with environments was not refused: %s", text)
	}
	owner.call("manage_site", map[string]any{"command": "grant", "site": site.name, "project": project, "level": "manage"})
	if !publishes2910(t, peer, site.name) {
		t.Errorf("a Member named by email cannot publish under a manage grant")
	}
	// The grant follows the team: the same person made a Viewer only reads.
	owner.call("manage_project", map[string]any{"command": "set_member", "project": project, "email": emailPeer2892, "role": "viewer"})
	if publishes2910(t, peer, site.name) {
		t.Errorf("a Viewer publishes under a manage grant")
	}
	if !opens2910(t, peer, site.name) {
		t.Errorf("a Viewer under a manage grant does not read the site")
	}
	// Off the team, nothing.
	owner.call("manage_project", map[string]any{"command": "remove_member", "project": project, "email": emailPeer2892})
	if opens2910(t, peer, site.name) {
		t.Errorf("someone removed from the team still opens the site")
	}
}

// TestIssue2910_TheGrantNeedsAndGoesWithTheLink: a project the site is not
// linked to is refused; unlinking the site removes the grant.
func TestIssue2910_TheGrantNeedsAndGoesWithTheLink(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	site, project := teamSite2910(t, "member")
	other := project2892(t, owner, "Unlinked", "")
	if _, text, _ := owner.callRaw("manage_site", map[string]any{"command": "grant", "site": site.name, "project": other}); !strings.Contains(text, "link the site to the project first") {
		t.Errorf("a grant to a project the site is not linked to: %s", text)
	}

	owner.call("manage_site", map[string]any{"command": "grant", "site": site.name, "project": project})
	owner.call("manage_project", map[string]any{"command": "unlink", "project": project, "kind": "site", "item": site.name})
	if opens2910(t, peer, site.name) {
		t.Errorf("the team still opens the site after the project unlinked it")
	}
	listed := owner.call("manage_site", map[string]any{"command": "get", "site": site.name})
	if strings.Contains(text2892(listed["team_grants"]), project) {
		t.Errorf("the grant outlived the link: %v", listed["team_grants"])
	}
}

// TestIssue2910_ThePortalRoutesDoWhatTheToolDoes: the site's Access page
// lists the projects it may grant, grants, lists and removes.
func TestIssue2910_ThePortalRoutesDoWhatTheToolDoes(t *testing.T) {
	peer := connectAs(t, keyPeer2892)
	site, project := teamSite2910(t, "member")

	status, list := site.rest(t, keyOwner2892, http.MethodGet, "/team-grants", nil)
	if status != http.StatusOK || !strings.Contains(text2892(list["projects"]), project) || text2892(list["grants"]) != "[]" {
		t.Fatalf("GET team-grants: %d %v", status, list)
	}
	status, got := site.rest(t, keyOwner2892, http.MethodPut, "/team-grants/"+project, map[string]any{"level": "view", "environments": []string{"dev"}})
	if status != http.StatusOK || got["level"] != "view" {
		t.Fatalf("PUT team-grants: %d %v", status, got)
	}
	if !opens2910(t, peer, site.name) {
		t.Errorf("the team does not open the site after the portal's grant")
	}
	if status, _ := site.rest(t, keyPeer2892, http.MethodPut, "/team-grants/"+project, map[string]any{"level": "manage"}); status < 400 {
		t.Errorf("someone who does not manage the site granted from the portal: %d", status)
	}
	if status, _ := site.rest(t, keyOwner2892, http.MethodDelete, "/team-grants/"+project, nil); status != http.StatusNoContent {
		t.Errorf("DELETE team-grants: %d", status)
	}
	if opens2910(t, peer, site.name) {
		t.Errorf("the team still opens the site after the portal removed the grant")
	}
}
