//go:build integration

package acceptance

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #2996: a project holds its data too. An administrator links
// a webhook source, whose summary the team then reads and whose secret no
// answer carries; a project links a catalog table; what the project's work
// uses that the project does not link is listed, named to a reader who may
// open it and counted to one who may not.
//
// Wire forms: manage_project takes command, project, email, role, kind and
// item as strings, one form each, sent as literal tools/call params; POST
// /api/v1/portal/scripts/{id}/handlers takes kind and event_source as strings
// in a JSON body; GET /api/v1/portal/projects/{id} and GET
// /api/v1/portal/project-webhook-sources take no parameters.

// secretForms2996 is the source's secret as written and in each encoding a
// sink could hold it in.
func secretForms2996(secret string) []string {
	quoted, _ := json.Marshal(secret)
	return []string{
		secret, base64.StdEncoding.EncodeToString([]byte(secret)), hex.EncodeToString([]byte(secret)),
		url.QueryEscape(secret), strings.Trim(string(quoted), `"`),
	}
}

// noSecret2996 fails when any form of the secret is in what was answered.
func noSecret2996(t *testing.T, where string, answer any, secret string) {
	t.Helper()
	text := text2892(answer)
	for _, form := range secretForms2996(secret) {
		if strings.Contains(text, form) {
			t.Errorf("%s carries the source's secret (%q)", where, form)
		}
	}
}

// sourceProject2996 is a webhook source, an automation the peer owns that runs
// for it, and a project the owner leads with the peer a Member who linked the
// automation.
type sourceProject2996 struct {
	source, secret, automation, project string
}

func newSourceProject2996(t *testing.T) sourceProject2996 {
	t.Helper()
	admin, owner, peer := connect(t), connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	s := sourceProject2996{source: issue1870Name("acc-2996"), secret: "whsec_2996_" + unique1579()}
	issue1870Create(t, admin, issue1870HMAC(s.source, s.secret, map[string]any{"event_id_path": "$.id"}))

	name := endpointName("acc-2996")
	peer.saveScript(map[string]any{"command": "create", "name": name, "source": issue2434Tick}, nil)
	t.Cleanup(func() { _, _, _ = peer.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	s.automation = issue2179ScriptID(t, peer, name)
	// Only an administrator names a source no form of theirs made.
	if status, body := admin.rest(http.MethodPost, "/api/v1/portal/scripts/"+s.automation+"/handlers",
		jsonBody(t, map[string]any{"kind": "webhook", "event_source": s.source})); status >= 300 {
		t.Fatalf("an administrator's webhook handler on the peer's automation: %d %v", status, body)
	}

	s.project = project2892(t, owner, "Data", "")
	owner.call("manage_project", map[string]any{"command": "set_member", "project": s.project, "email": emailPeer2892, "role": "member"})
	peer.call("manage_project", map[string]any{"command": "link", "project": s.project, "kind": "automation", "item": s.automation})
	return s
}

// TestIssue2996_WhatTheWorkUsesIsNamedOrCounted: the source the automation
// runs for is listed under uses, named to an administrator and counted, not
// named, to a Member who cannot open it.
func TestIssue2996_WhatTheWorkUsesIsNamedOrCounted(t *testing.T) {
	admin, peer := connect(t), connectAs(t, keyPeer2892)
	s := newSourceProject2996(t)

	seen := admin.call("manage_project", map[string]any{"command": "get", "project": s.project})
	uses, _ := seen["uses"].(map[string]any)
	if !strings.Contains(text2892(uses["unlinked"]), s.source) || !strings.Contains(text2892(uses["unlinked"]), s.automation) {
		t.Errorf("an administrator is not told the automation uses %s: %v", s.source, seen["uses"])
	}
	noSecret2996(t, "manage_project get (administrator)", seen, s.secret)

	theirs := peer.call("manage_project", map[string]any{"command": "get", "project": s.project})
	if strings.Contains(text2892(theirs), s.source) {
		t.Errorf("a Member who cannot open the source is told its name: %v", theirs["uses"])
	}
	tuses, _ := theirs["uses"].(map[string]any)
	if hidden, _ := tuses["hidden"].(float64); hidden < 1 {
		t.Errorf("the Member is not told something is hidden: %v", theirs["uses"])
	}
	// The portal reads what the work uses from its own route (#3000).
	for _, path := range []string{"/api/v1/portal/projects/" + s.project, "/api/v1/portal/projects/" + s.project + "/uses"} {
		status, portal := peer.rest(http.MethodGet, path, nil)
		if status != http.StatusOK || strings.Contains(text2892(portal), s.source) {
			t.Errorf("%s names the hidden source to the Member: %d", path, status)
		}
	}
	status, portalUses := peer.rest(http.MethodGet, "/api/v1/portal/projects/"+s.project+"/uses", nil)
	if hidden, _ := portalUses["hidden"].(float64); status != http.StatusOK || hidden < 1 {
		t.Errorf("the portal does not tell the Member something is hidden: %d %v", status, portalUses)
	}
}

// TestIssue2996_OnlyAnAdministratorLinksASourceAndTheTeamReadsItsSummary: a
// Lead is refused; an administrator links it; the Member then reads its
// summary and never its secret.
func TestIssue2996_OnlyAnAdministratorLinksASourceAndTheTeamReadsItsSummary(t *testing.T) {
	admin, owner, peer := connect(t), connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	s := newSourceProject2996(t)

	if text := refused2892(t, owner, map[string]any{"command": "link", "project": s.project, "kind": "webhook_source", "item": s.source}); text == "" {
		t.Errorf("a Lead linked a webhook source")
	}
	status, offered := owner.rest(http.MethodGet, "/api/v1/portal/project-webhook-sources", nil)
	if status != http.StatusOK || strings.Contains(text2892(offered), s.source) {
		t.Errorf("a Lead is offered webhook sources to link: %d %v", status, offered)
	}
	status, offered = admin.rest(http.MethodGet, "/api/v1/portal/project-webhook-sources", nil)
	if status != http.StatusOK || !strings.Contains(text2892(offered), s.source) {
		t.Errorf("an administrator is not offered the source: %d", status)
	}
	noSecret2996(t, "project-webhook-sources", offered, s.secret)

	admin.call("manage_project", map[string]any{"command": "link", "project": s.project, "kind": "webhook_source", "item": s.source})
	items := peer.call("manage_project", map[string]any{"command": "items", "project": s.project, "kind": "webhook_source"})
	if !strings.Contains(text2892(items), s.source) || !strings.Contains(text2892(items), "events_last_day") {
		t.Errorf("the Member does not read the linked source's summary: %v", items)
	}
	noSecret2996(t, "manage_project items (Member)", items, s.secret)
	got := peer.call("manage_project", map[string]any{"command": "get", "project": s.project})
	noSecret2996(t, "manage_project get (Member)", got, s.secret)
	if uses, _ := got["uses"].(map[string]any); strings.Contains(text2892(uses["unlinked"]), s.source) {
		t.Errorf("a linked source is still listed as unlinked: %v", uses)
	}
	_, portal := peer.rest(http.MethodGet, "/api/v1/portal/projects/"+s.project, nil)
	noSecret2996(t, "GET /portal/projects/{id} (Member)", portal, s.secret)
	_, portalUses := peer.rest(http.MethodGet, "/api/v1/portal/projects/"+s.project+"/uses", nil)
	noSecret2996(t, "GET /portal/projects/{id}/uses (Member)", portalUses, s.secret)

	// Someone on no team reads nothing of it.
	outsider := connectAs(t, keyOutsider2892)
	if res, text, _ := outsider.callRaw("manage_project", map[string]any{"command": "items", "project": s.project}); !res.IsError || strings.Contains(text, s.source) {
		t.Errorf("someone on no team reads the project's source: %s", text)
	}
}

// TestIssue2996_AProjectLinksACatalogTable: a table is linked by its
// mcp:dataset: reference and listed to the team.
func TestIssue2996_AProjectLinksACatalogTable(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	id := project2892(t, owner, "Sales data", "")
	const table = "mcp:dataset:(trino,acme,iceberg.retail.daily_sales)"
	owner.call("manage_project", map[string]any{"command": "link", "project": id, "kind": "dataset", "item": table})
	items := owner.call("manage_project", map[string]any{"command": "items", "project": id, "kind": "dataset"})
	if !strings.Contains(text2892(items), "daily_sales") {
		t.Errorf("the linked table is not listed: %v", items)
	}
	of := owner.call("manage_project", map[string]any{"command": "projects_of", "kind": "dataset", "item": table})
	if !strings.Contains(text2892(of), id) {
		t.Errorf("the table's projects do not name the project: %v", of)
	}
}
