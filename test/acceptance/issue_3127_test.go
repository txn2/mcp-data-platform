//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #3127: manage_script list narrows to one person's scripts
// with owner_email, lists each script without its description with
// brief=true, and says how many matched when its limit cut the list; the
// portal's Scripts list filters by author with the same filter (GET
// /api/v1/portal/scripts?owner=). Who owns what is not private, so any caller
// may list another person's scripts.
//
// Wire forms: manage_script's command, owner_email and search are strings,
// brief a JSON boolean, limit a JSON integer; each admits one form and is sent
// as a literal tools/call parameter. The portal route is a GET with owner and
// search as query parameters.

// script3127 saves a script for c with a long description, removed when the
// test ends, and answers its owner's address.
func script3127(t *testing.T, c *client, name string) string {
	t.Helper()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "source": "def main():\n    \"\"\"Prints one.\"\"\"\n    print(1)\n",
		"description": "Acceptance #3127. " + strings.Repeat("A paragraph about what this script does and why. ", 30),
	}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	got := c.call("manage_script", map[string]any{"command": "get", "name": name})
	owner, _ := got["owner_email"].(string)
	if owner == "" {
		t.Fatalf("manage_script get names no owner: %v", got)
	}
	return owner
}

// listed3127 is the rows a list answered.
func listed3127(out map[string]any) []map[string]any {
	return asList(out["scripts"])
}

// TestIssue3127_OwnerEmailListsOnlyThatPersonsScripts: another caller lists
// one person's scripts and gets theirs alone.
func TestIssue3127_OwnerEmailListsOnlyThatPersonsScripts(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, keyOwner2616)
	stamp := unique1579()
	ownerEmail := script3127(t, owner, "acc3127-owner-a-"+stamp)
	script3127(t, owner, "acc3127-owner-b-"+stamp)
	adminEmail := script3127(t, admin, "acc3127-admin-"+stamp)
	if ownerEmail == adminEmail {
		t.Fatalf("the two keys are one person (%s)", ownerEmail)
	}
	out := admin.call("manage_script", map[string]any{"command": "list", "owner_email": ownerEmail, "search": "acc3127-"})
	rows := listed3127(out)
	names := map[string]bool{}
	for _, r := range rows {
		if r["owner_email"] != ownerEmail {
			t.Errorf("a row owned by %v is listed under owner_email=%s", r["owner_email"], ownerEmail)
		}
		names[asString(r["name"])] = true
	}
	if !names["acc3127-owner-a-"+stamp] || !names["acc3127-owner-b-"+stamp] || names["acc3127-admin-"+stamp] {
		t.Errorf("owner_email=%s listed %v", ownerEmail, names)
	}
}

// TestIssue3127_BriefListsNoDescriptions: brief rows carry the identifying
// fields and no description, so the answer does not grow with descriptions.
func TestIssue3127_BriefListsNoDescriptions(t *testing.T) {
	c := connect(t)
	stamp := unique1579()
	for _, n := range []string{"a", "b", "c"} {
		script3127(t, c, "acc3127-brief-"+n+"-"+stamp)
	}
	full := c.call("manage_script", map[string]any{"command": "list", "search": "acc3127-brief-"})
	brief := c.call("manage_script", map[string]any{"command": "list", "search": "acc3127-brief-", "brief": true})
	rows := listed3127(brief)
	if len(rows) < 3 {
		t.Fatalf("brief listed %d rows: %v", len(rows), brief)
	}
	for _, r := range rows {
		if _, has := r["description"]; has {
			t.Errorf("a brief row carries a description: %v", r)
		}
		for _, k := range []string{"name", "display_name", "owner_email", "category", "tags", "status", "version"} {
			if _, has := r[k]; !has {
				t.Errorf("a brief row lacks %s: %v", k, r)
			}
		}
	}
	f, _ := json.Marshal(full)
	b, _ := json.Marshal(brief)
	if len(b)*3 > len(f) {
		t.Errorf("the brief answer (%d bytes) is not far smaller than the full one (%d bytes)", len(b), len(f))
	}
}

// TestIssue3127_AListCutByItsLimitReportsTheTotal.
func TestIssue3127_AListCutByItsLimitReportsTheTotal(t *testing.T) {
	c := connect(t)
	stamp := unique1579()
	for _, n := range []string{"a", "b", "c"} {
		script3127(t, c, "acc3127-cut-"+n+"-"+stamp)
	}
	out := c.call("manage_script", map[string]any{"command": "list", "search": "acc3127-cut-", "brief": true, "limit": 2})
	if len(listed3127(out)) != 2 || out["truncated"] != true {
		t.Fatalf("limit 2 did not cut the list: %v", out)
	}
	if total, _ := out["total"].(float64); total < 3 {
		t.Errorf("total = %v; want every match (3 or more)", out["total"])
	}
	if !strings.Contains(asString(out["message"]), "of") {
		t.Errorf("the message does not say how many matched: %v", out["message"])
	}
	whole := c.call("manage_script", map[string]any{"command": "list", "search": "acc3127-cut-" + "a-" + stamp})
	if _, has := whole["total"]; has {
		t.Errorf("a list the limit did not cut carries a total: %v", whole)
	}
}

// TestIssue3127_ThePortalFiltersByAuthorWithTheSameFilter: the Scripts page's
// author filter answers the scripts manage_script list answers for the same
// owner.
func TestIssue3127_ThePortalFiltersByAuthorWithTheSameFilter(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, keyOwner2616)
	stamp := unique1579()
	ownerEmail := script3127(t, owner, "acc3127-portal-"+stamp)
	script3127(t, admin, "acc3127-portal-admin-"+stamp)
	status, body := admin.rest(http.MethodGet, "/api/v1/portal/scripts?owner="+url.QueryEscape(ownerEmail)+"&search=acc3127-portal-", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the portal list answered %d: %v", status, body)
	}
	portal := map[string]bool{}
	for _, row := range asList(body["data"]) {
		s, _ := row["script"].(map[string]any)
		if s["owner_email"] != ownerEmail {
			t.Errorf("the portal lists a script by %v under author %s", s["owner_email"], ownerEmail)
		}
		portal[asString(s["name"])] = true
	}
	tool := map[string]bool{}
	for _, r := range listed3127(admin.call("manage_script", map[string]any{"command": "list", "owner_email": ownerEmail, "search": "acc3127-portal-"})) {
		tool[asString(r["name"])] = true
	}
	if !portal["acc3127-portal-"+stamp] || len(portal) != len(tool) {
		t.Errorf("the portal lists %v and the tool %v for the same author", portal, tool)
	}
}
