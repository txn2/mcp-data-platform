//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #2999: a project's "used by this project's work" list named each
// connection a linked automation uses by its name alone, and gave it the kind
// of the first connection of that name, so with a Trino and an S3 connection
// both named warehouse, an automation calling only trino_query on it was
// listed as using the S3 one. A connection's identity is its kind and name: a
// use is now named "<kind>/<name>", the kind the call reaches, and a link
// made from the list links that connection.
//
// Wire forms: manage_project's command, project, kind and item are strings,
// sent as literal tools/call params; manage_script's command, name and source
// are strings; the portal project read is a GET with no body; the connection
// saves are admin REST bodies whose config fields are strings, a number
// (port) and booleans (ssl, use_path_style), the one form each admits.

// twoConnections2999 saves a Trino and an S3 connection under one new name.
func twoConnections2999(t *testing.T, admin *client) string {
	t.Helper()
	name := fmt.Sprintf("acc-2999-%d", time.Now().UnixNano())
	for kind, cfg := range map[string]map[string]any{
		"trino": {"host": "trino.example.com", "port": 443, "user": "svc", "ssl": true, "catalog": "memory"},
		"s3": {
			"endpoint": "http://s3.example.com", "region": "us-east-1",
			"access_key_id": "acc-2999", "secret_access_key": "acc-2999-secret", "use_path_style": true,
		},
	} {
		path := "/api/v1/admin/connection-instances/" + kind + "/" + name
		status := admin.restJSON(http.MethodPut, path, map[string]any{"config": cfg, "description": "Acceptance #2999"})
		if status != http.StatusOK && status != http.StatusCreated {
			t.Fatalf("saving the %s connection answered %d", kind, status)
		}
		t.Cleanup(func() { admin.rest(http.MethodDelete, path, http.NoBody) })
	}
	return name
}

// project2999 is a project linking an automation that calls only
// trino_query on conn.
func project2999(t *testing.T, admin *client, conn string) string {
	t.Helper()
	script := endpointName("acc-2999")
	src := fmt.Sprintf("def main():\n    \"\"\"Reads one row from the warehouse.\"\"\"\n"+
		"    return platform.call(\"trino_query\", {\"connection\": %q, \"sql\": \"SELECT 1\"})\n", conn)
	admin.saveScript(map[string]any{"command": "create", "name": script, "source": src}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": script}) })
	id := project2892(t, admin, "Warehouse", "")
	admin.call("manage_project", map[string]any{"command": "link", "project": id, "kind": "automation", "item": issue2179ScriptID(t, admin, script)})
	return id
}

// connectionUses2999 is the kind each unlisted connection use named conn
// carries, by its id, from manage_project get and from the portal read.
func connectionUses2999(t *testing.T, admin *client, project, conn string) map[string]map[string]string {
	t.Helper()
	got := map[string]map[string]string{}
	viaTool := admin.call("manage_project", map[string]any{"command": "get", "project": project})
	// The portal reads what the work uses from its own route (#3000).
	status, viaPortal := admin.rest(http.MethodGet, "/api/v1/portal/projects/"+project+"/uses", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the portal uses read answered %d", status)
	}
	toolUses, _ := viaTool["uses"].(map[string]any)
	for surface, uses := range map[string]map[string]any{"manage_project get": toolUses, "portal": viaPortal} {
		got[surface] = map[string]string{}
		list, _ := uses["unlinked"].([]any)
		for _, raw := range list {
			dep, _ := raw.(map[string]any)
			if dep["kind"] != "connection" || dep["name"] != conn {
				continue
			}
			facts, _ := dep["facts"].(map[string]any)
			got[surface][fmt.Sprint(dep["id"])] = fmt.Sprint(facts["kind"])
		}
	}
	return got
}

// TestIssue2999_TheUseNamesTheConnectionTheCallReaches is the ticket's
// reproduction: the automation calls trino_query on a name a Trino and an S3
// connection share, and both surfaces list the Trino one only.
func TestIssue2999_TheUseNamesTheConnectionTheCallReaches(t *testing.T) {
	admin := connect(t)
	conn := twoConnections2999(t, admin)
	project := project2999(t, admin, conn)
	for surface, uses := range connectionUses2999(t, admin, project, conn) {
		if len(uses) != 1 || uses["trino/"+conn] != "trino" {
			t.Errorf("%s lists %v, want only trino/%s of kind trino", surface, uses, conn)
		}
	}
}

// TestIssue2999_LinkingFromTheListLinksThatConnection: the id the list gives
// links the Trino connection, after which the use is no longer unlinked; a
// project that linked the connection by its name alone, before, is linked
// too.
func TestIssue2999_LinkingFromTheListLinksThatConnection(t *testing.T) {
	admin := connect(t)
	conn := twoConnections2999(t, admin)
	for label, item := range map[string]string{"the list's id": "trino/" + conn, "the name alone": conn} {
		project := project2999(t, admin, conn)
		admin.call("manage_project", map[string]any{"command": "link", "project": project, "kind": "connection", "item": item})
		for surface, uses := range connectionUses2999(t, admin, project, conn) {
			if len(uses) != 0 {
				t.Errorf("linked by %s, %s still lists %v as unlinked", label, surface, uses)
			}
		}
		out := admin.call("manage_project", map[string]any{"command": "get", "project": project})
		if !containsLinkedConnection2999(out, item) {
			t.Errorf("linked by %s, the project does not list the connection: %v", label, out["items"])
		}
	}
}

// containsLinkedConnection2999 reports whether a project read lists the
// connection linked under id.
func containsLinkedConnection2999(out map[string]any, id string) bool {
	items, _ := out["items"].(map[string]any)
	list, _ := items["connection"].([]any)
	for _, raw := range list {
		if it, _ := raw.(map[string]any); it["id"] == id {
			return true
		}
	}
	return false
}
