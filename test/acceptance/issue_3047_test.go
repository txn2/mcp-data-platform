//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3047: "Used by this project's work" on a project's Overview
// is a table with one row for each connection, webhook source and table the
// work uses, sorted by a heading, narrowed by the page's search, and folded
// away for a reader until they open it again. Two connections of one name are
// told apart by their kind. What a reader cannot open is counted and never
// named. The data behind it, from manage_project and the portal route, keeps
// the shape it had.
//
// Wire forms: manage_project's command, project, kind, item, email and role
// are strings; manage_script's command, name and source are strings; the
// handler POST takes kind and event_source as JSON strings; GET
// /api/v1/portal/projects/{id}/uses has no body. No tool parameter changed.

// projectBrowser3047 runs the named case of ui/e2e/project-pages, signed in
// with key, with what the case reads as fixture under name.
func projectBrowser3047(t *testing.T, grep, key, name string, fixture any) {
	t.Helper()
	raw, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/project-pages/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "PROJECT_BASE_URL="+baseURL(), "PROJECT_API_KEY="+key, name+"="+string(raw))
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// uses3047 is what ui/e2e/project-pages/uses.spec.ts reads as USES.
type uses3047 struct {
	Project      string `json:"project"`
	Connection   string `json:"connection"`
	Source       string `json:"source"`
	Table        string `json:"table"`
	Automation   string `json:"automation"`
	AutomationID string `json:"automationID"`
	Hidden       int    `json:"hidden"`
}

// caller3047 is an automation calling one tool on conn, linked to project.
func caller3047(t *testing.T, admin *client, project, tool, conn string) (id, name string) {
	t.Helper()
	name = endpointName("acc-3047")
	src := fmt.Sprintf("def main():\n    \"\"\"Calls one tool on a connection.\"\"\"\n"+
		"    return platform.call(%q, {\"connection\": %q%s})\n", tool, conn, map[string]string{"trino_query": `, "sql": "SELECT 1"`}[tool])
	admin.saveScript(map[string]any{"command": "create", "name": name, "source": src}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	id = issue2179ScriptID(t, admin, name)
	admin.call("manage_project", map[string]any{"command": "link", "project": project, "kind": "automation", "item": id})
	return id, name
}

// reader3047 is an automation that has run, reading a table and exporting it
// as a registered one, linked to project. It returns the table read.
func reader3047(t *testing.T, admin *client, project string) string {
	t.Helper()
	schema := schema1918(t, admin, "3047", "src")
	exec1918(admin, "CREATE TABLE memory."+schema+".src (id bigint, name varchar)")
	exec1918(admin, "INSERT INTO memory."+schema+".src VALUES (1, 'north')")
	stamp := unique1579()
	name, table := "acc-3047-read-"+stamp, "acc_3047_"+stamp
	admin.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3047: reads a table and exports it as a registered table.",
		"source": fmt.Sprintf(script1922, conn1918, schema, stamp+".jsonl", scratchResourceConnection, table),
	}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	run := admin.call("run_script", map[string]any{"name": name, "wait_seconds": 120})
	if run["status"] != "succeeded" {
		t.Fatalf("the run did not succeed: %v", run)
	}
	_, registration := registration1922(t, admin, run, table)
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_table", map[string]any{"action": "unregister", "registration_id": registration})
	})
	admin.call("manage_project", map[string]any{"command": "link", "project": project, "kind": "automation", "item": issue2179ScriptID(t, admin, name)})
	// A project lists the tables the catalog holds, and a scan is what adds one.
	scan1918(t, admin)
	return ref1918(schema, "src")
}

// unlinked3047 is what the project's work uses, by the portal's route.
func unlinked3047(t *testing.T, c *client, project string) (map[string]any, []map[string]any) {
	t.Helper()
	status, uses := c.rest(http.MethodGet, "/api/v1/portal/projects/"+project+"/uses", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the portal uses read answered %d: %v", status, uses)
	}
	list, _ := uses["unlinked"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, raw := range list {
		dep, _ := raw.(map[string]any)
		out = append(out, dep)
	}
	return uses, out
}

// use3047 is the one thing used of kind with id, failing when it is absent.
func use3047(t *testing.T, deps []map[string]any, kind, id string) map[string]any {
	t.Helper()
	for _, dep := range deps {
		if dep["kind"] == kind && dep["id"] == id {
			return dep
		}
	}
	t.Fatalf("the uses do not list the %s %s: %v", kind, id, deps)
	return nil
}

// TestIssue3047_TheWorkIsATableOfWhatItUses: a project whose automations use
// two connections of one name, a webhook source and a table lists each once,
// in the shape the data had, the same through the tool and the portal; the
// browser reads them as rows that sort, open, narrow and fold.
func TestIssue3047_TheWorkIsATableOfWhatItUses(t *testing.T) {
	admin := connectFor(t, 10*time.Minute)
	conn := twoConnections2999(t, admin)
	project := project2892(t, admin, "Warehouse", "")
	id, name := caller3047(t, admin, project, "trino_query", conn)
	caller3047(t, admin, project, "s3_list", conn)

	source := issue1870Name("acc-3047")
	issue1870Create(t, admin, issue1870HMAC(source, "whsec_3047_"+unique1579(), map[string]any{"event_id_path": "$.id"}))
	if status, body := admin.rest(http.MethodPost, "/api/v1/portal/scripts/"+id+"/handlers",
		jsonBody(t, map[string]any{"kind": "webhook", "event_source": source})); status >= 300 {
		t.Fatalf("saving the webhook handler: %d %v", status, body)
	}
	table := reader3047(t, admin, project)

	portal, deps := unlinked3047(t, admin, project)
	tool, _ := admin.call("manage_project", map[string]any{"command": "get", "project": project})["uses"].(map[string]any)
	shape3047(t, "the portal", portal)
	shape3047(t, "manage_project get", tool)
	if a, b := text2892(portal), text2892(tool); a != b {
		t.Errorf("the portal and manage_project say different things are used:\n%s\n%s", a, b)
	}
	for _, kind := range []string{"trino", "s3"} {
		facts, _ := use3047(t, deps, "connection", kind+"/"+conn)["facts"].(map[string]any)
		if facts["kind"] != kind {
			t.Errorf("the %s connection is not told apart by its kind: %v", kind, facts)
		}
	}
	f := uses3047{
		Project: project, Connection: conn, Automation: name, AutomationID: id,
		Source: asString(use3047(t, deps, "webhook_source", source)["name"]),
		Table:  asString(use3047(t, deps, "dataset", table)["name"]),
	}
	for _, grep := range []string{
		"each thing used is a row that sorts, opens and narrows",
		"collapsed, it stays collapsed",
		"on a phone the page does not scroll sideways",
	} {
		projectBrowser3047(t, grep, devAPIKey(), "USES", f)
	}
}

// shape3047 checks the uses carry the fields they always have and no other.
func shape3047(t *testing.T, where string, uses map[string]any) {
	t.Helper()
	keys3047(t, where+"'s uses", uses, []string{"unlinked", "hidden"}, nil)
	list, _ := uses["unlinked"].([]any)
	for _, raw := range list {
		dep, _ := raw.(map[string]any)
		keys3047(t, where+"'s dependency", dep, []string{"kind", "id", "name", "facts", "used_by"}, []string{"path", "uses", "uses_hidden"})
		by, _ := dep["used_by"].([]any)
		for _, raw := range by {
			work, _ := raw.(map[string]any)
			keys3047(t, where+"'s used_by", work, []string{"kind", "id"}, []string{"name"})
		}
	}
}

// keys3047 checks an object has every field wanted, and none but those and the optional ones.
func keys3047(t *testing.T, where string, got map[string]any, want, optional []string) {
	t.Helper()
	for _, k := range want {
		if _, ok := got[k]; !ok {
			t.Errorf("%s has no %s: %v", where, k, got)
		}
	}
	for k := range got {
		if !slices.Contains(want, k) && !slices.Contains(optional, k) {
			t.Errorf("%s carries %s, which it did not before: %v", where, k, got)
		}
	}
}

// TestIssue3047_WhatTheReaderCannotOpenIsCountedNotNamed: a Member who cannot
// open the webhook source an automation uses is told how many more there are,
// with no name in the data or on the page.
func TestIssue3047_WhatTheReaderCannotOpenIsCountedNotNamed(t *testing.T) {
	s := newSourceProject2996(t)
	peer := connectAs(t, keyPeer2892)
	uses, _ := unlinked3047(t, peer, s.project)
	hidden, _ := uses["hidden"].(float64)
	if hidden < 1 || strings.Contains(text2892(uses), s.source) {
		t.Fatalf("the Member's uses name the source or count nothing hidden: %v", uses)
	}
	projectBrowser3047(t, "what the reader cannot open is counted and not named", keyPeer2892, "USES",
		uses3047{Project: s.project, Source: s.source, Hidden: int(hidden)})
}
