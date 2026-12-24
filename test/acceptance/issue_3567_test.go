//go:build integration

package acceptance

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// Issue #3567: a project's Resources folder works in every tool that takes a
// library. A Member's agent creates, lists, reads, updates, copies, moves,
// extracts into and deletes files there and the portal shows them; a Viewer
// reads and is told who writes; someone off the team, and an administrator
// naming no project, are answered as for a project that does not exist; the
// role is read on every call and on every use of an upload link; each export
// tool, a managed script and a site's folders take it; and manage_project get
// hands over the values the next call needs.
//
// Wire forms: manage_resource takes action, scope, scope_id, path, filename,
// display_name, description, content, content_base64, content_type, reference,
// folder and if_exists as strings, filenames as an array of strings and
// size_bytes as a JSON number; every export's resource, manage_asset's
// included, is a typed object of strings closed to unknown keys; manage_site
// update takes media as an array of {prefix, scope, scope_id, folder} objects
// with content a boolean; manage_project takes strings. One form each, sent as
// literal tools/call params.

const folder3567 = "acceptance-3567"

// file3567 is a small text file as a create takes it.
func file3567(project, name string, extra map[string]any) map[string]any {
	args := map[string]any{
		"action": "create", "scope": "project", "scope_id": project, "path": folder3567, "filename": name,
		"display_name": "Acceptance 3567 " + name, "description": "A project's file (#3567).",
		"content": "the plan\n", "content_type": "text/plain",
	}
	for k, v := range extra {
		args[k] = v
	}
	return args
}

// refusal3567 is a call's refusal, failing when the call went through.
func refusal3567(t *testing.T, c *client, tool string, args map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw(tool, args)
	if err != nil {
		t.Fatalf("%s %v: %v", tool, args["action"], err)
	}
	if !res.IsError {
		t.Fatalf("%s %v went through: %s", tool, args["action"], text)
	}
	return text
}

// names3567 is the filenames of a listing's rows, sorted.
func names3567(out map[string]any) []string {
	names := []string{}
	rows, _ := out["resources"].([]any)
	for _, r := range rows {
		row, _ := r.(map[string]any)
		names = append(names, fmt.Sprint(row["filename"]))
	}
	slices.Sort(names)
	return names
}

// team3567 is a project of the owner's with the peer in the given role.
func team3567(t *testing.T, role string) (owner, peer *client, project string) {
	t.Helper()
	owner, peer = connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	project = project2892(t, owner, "Warehouse move", "")
	role3567(owner, project, role)
	return owner, peer, project
}

func role3567(owner *client, project, role string) {
	owner.call("manage_project", map[string]any{"command": "set_member", "project": project, "email": emailPeer2892, "role": role})
}

// TestIssue3567_AMemberWorksInTheFolder: every action, through the client,
// with the portal's Resources tab showing the result.
func TestIssue3567_AMemberWorksInTheFolder(t *testing.T) {
	_, peer, project := team3567(t, "member")
	made := peer.call("manage_resource", file3567(project, "plan.txt", nil))
	ref := asString(made["reference"])
	if made["uri"] != "mcp://project/"+project+"/"+folder3567+"/plan.txt" {
		t.Errorf("filed at %v", made["uri"])
	}
	portal := "/api/v1/resources?scope=project&scope_id=" + url.QueryEscape(project)
	if _, seen := peer.rest(http.MethodGet, portal, nil); !slices.Equal(names3567(seen), []string{"plan.txt"}) {
		t.Errorf("the project's Resources tab lists %v", names3567(seen))
	}

	at := map[string]any{"scope": "project", "scope_id": project, "path": folder3567}
	with := func(action string, more map[string]any) map[string]any {
		args := map[string]any{"action": action}
		for k, v := range at {
			args[k] = v
		}
		for k, v := range more {
			args[k] = v
		}
		return args
	}
	if got := peer.call("manage_resource", with("list", nil)); !slices.Equal(names3567(got), []string{"plan.txt"}) {
		t.Errorf("list answers %v", names3567(got))
	}
	if got := peer.call("manage_resource", with("get", map[string]any{"filename": "plan.txt"})); got["found"] != true {
		t.Errorf("get by address: %v", got)
	}
	peer.call("manage_resource", map[string]any{"action": "update", "reference": ref, "description": "The plan, agreed."})
	replaced := peer.call("manage_resource", file3567(project, "plan.txt", map[string]any{"if_exists": "replace", "content": "the plan, again\n"}))
	if replaced["reference"] != ref || replaced["version"] != float64(2) {
		t.Errorf("a create told to replace: %v", replaced)
	}
	peer.call("manage_resource", with("copy", map[string]any{"reference": ref, "filename": "plan-copy.txt"}))
	peer.call("manage_resource", with("move", map[string]any{"reference": ref, "path": folder3567 + "/agreed"}))
	if link := peer.call("manage_resource", map[string]any{"action": "download_link", "reference": ref}); asString(link["url"]) == "" {
		t.Errorf("no download link: %v", link)
	}

	zip := issue1879Zip(t, issue1879Entry{name: "a.txt", body: "a"}, issue1879Entry{name: "sub/b.txt", body: "b"})
	archive := peer.call("manage_resource", file3567(project, "bundle.zip", map[string]any{
		"content": "", "content_base64": base64.StdEncoding.EncodeToString(zip), "content_type": "application/zip",
	}))
	peer.call("manage_resource", with("extract", map[string]any{"reference": archive["reference"], "path": folder3567 + "/bundle"}))

	_, seen := peer.rest(http.MethodGet, portal, nil)
	if want := []string{"a.txt", "b.txt", "bundle.zip", "plan-copy.txt", "plan.txt"}; !slices.Equal(names3567(seen), want) {
		t.Errorf("the project's Resources tab lists %v, want %v", names3567(seen), want)
	}

	// Out to the Member's own library and back, then deleted.
	peer.call("manage_resource", map[string]any{"action": "move", "reference": ref, "scope": "user", "path": folder3567})
	peer.call("manage_resource", with("move", map[string]any{"reference": ref}))
	peer.call("manage_resource", with("delete", map[string]any{"filenames": []string{"plan.txt", "plan-copy.txt", "bundle.zip"}}))
	_, seen = peer.rest(http.MethodGet, portal, nil)
	if want := []string{"a.txt", "b.txt"}; !slices.Equal(names3567(seen), want) {
		t.Errorf("after the delete the tab lists %v, want %v", names3567(seen), want)
	}
}

// TestIssue3567_AViewerReads: a Viewer lists and reads, and every write is
// refused naming who writes there, a file they uploaded as a Member included.
func TestIssue3567_AViewerReads(t *testing.T) {
	owner, peer, project := team3567(t, "member")
	ref := asString(peer.call("manage_resource", file3567(project, "plan.txt", nil))["reference"])
	own := asString(peer.call("manage_resource", file3567(project, "own-"+unique1579()+".txt", map[string]any{"scope": "user", "scope_id": ""}))["reference"])
	t.Cleanup(func() {
		_, _, _ = peer.callRaw("manage_resource", map[string]any{"action": "delete", "reference": own})
	})
	role3567(owner, project, "viewer")

	if got := peer.call("manage_resource", map[string]any{"action": "list", "scope": "project", "scope_id": project}); len(names3567(got)) != 1 {
		t.Errorf("a Viewer lists %v", names3567(got))
	}
	peer.call("manage_resource", map[string]any{"action": "get", "reference": ref})
	for name, args := range map[string]map[string]any{
		"create":  file3567(project, "new.txt", nil),
		"replace": {"action": "replace_content", "reference": ref, "content": "x", "content_type": "text/plain"},
		"update":  {"action": "update", "reference": ref, "description": "changed"},
		"copy":    {"action": "copy", "reference": own, "scope": "project", "scope_id": project, "path": folder3567},
		"move in": {"action": "move", "reference": own, "scope": "project", "scope_id": project, "path": folder3567},
		"move":    {"action": "move", "reference": ref, "path": "elsewhere"},
		"delete":  {"action": "delete", "reference": ref},
	} {
		if text := refusal3567(t, peer, "manage_resource", args); !strings.Contains(text, "Leads and Members") {
			t.Errorf("a Viewer's %s is refused with: %s", name, text)
		}
	}
	refusal3567(t, peer, "manage_resource", map[string]any{
		"action": "upload_link", "scope": "project", "scope_id": project, "path": folder3567, "filename": "x.txt",
		"content_type": "text/plain", "size_bytes": 10,
	})
}

// TestIssue3567_OffTheTeamIsNoProject: a person on no team is answered, for
// every action and every surface, as for an id that names no project; so no
// refusal, count or name confirms the project or a file in it.
func TestIssue3567_OffTheTeamIsNoProject(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	project := project2892(t, owner, "Hidden", "")
	owner.call("manage_resource", file3567(project, "plan.txt", nil))
	const none = "prj_3567_never_existed"
	own := peer.call("manage_resource", file3567(project, "own-"+unique1579()+".zip", map[string]any{
		"scope": "user", "scope_id": "", "content": "", "content_type": "application/zip",
		"content_base64": base64.StdEncoding.EncodeToString(issue1879Zip(t, issue1879Entry{name: "plan.txt", body: "a"})),
	}))
	ref := own["reference"]
	t.Cleanup(func() {
		_, _, _ = peer.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref})
	})
	asset := saveAsset1787(t, peer, "text/html", "<p>3567</p>")
	site := newSite2604(t, keyPeer2604, "acc3567-")

	answer := func(id, tool string, args map[string]any) string {
		sent := map[string]any{}
		for k, v := range args {
			sent[k] = v
		}
		switch tool {
		case "manage_asset":
			sent["resource"] = map[string]any{"scope": "project", "scope_id": id, "path": folder3567, "filename": "plan.txt"}
		case "manage_site":
			sent["media"] = []map[string]any{{"prefix": "/m/", "scope": "project", "scope_id": id, "folder": folder3567}}
		default:
			sent["scope"], sent["scope_id"], sent["path"] = "project", id, folder3567
		}
		_, text, err := peer.callRaw(tool, sent)
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		// The feedback hint is on a session's first refusal alone.
		return strings.ReplaceAll(withoutHint3259(text), id, "ID")
	}
	for name, call := range map[string]struct {
		tool string
		args map[string]any
	}{
		"create":      {"manage_resource", file3567("", "plan.txt", nil)},
		"replace":     {"manage_resource", file3567("", "plan.txt", map[string]any{"if_exists": "replace"})},
		"list":        {"manage_resource", map[string]any{"action": "list"}},
		"get":         {"manage_resource", map[string]any{"action": "get", "filename": "plan.txt"}},
		"copy":        {"manage_resource", map[string]any{"action": "copy", "reference": ref, "filename": "plan.txt"}},
		"move":        {"manage_resource", map[string]any{"action": "move", "reference": ref}},
		"extract":     {"manage_resource", map[string]any{"action": "extract", "reference": ref}},
		"delete":      {"manage_resource", map[string]any{"action": "delete", "filenames": []string{"plan.txt"}}},
		"upload_link": {"manage_resource", map[string]any{"action": "upload_link", "filename": "plan.txt", "content_type": "text/plain", "size_bytes": 10}},
		"export":      {"manage_asset", map[string]any{"action": "export", "asset_id": asset, "format": "html"}},
		"mount":       {"manage_site", map[string]any{"command": "update", "site": site.name}},
	} {
		hidden, absent := answer(project, call.tool, call.args), answer(none, call.tool, call.args)
		if hidden != absent {
			t.Errorf("%s tells a hidden project from none:\nhidden: %s\nabsent: %s", name, hidden, absent)
		}
	}

	// An administrator may write any project's folder, and is told when there
	// is no such project: nothing is filed in one that does not exist.
	admin := connect(t)
	if text := refusal3567(t, admin, "manage_resource", file3567(none, "plan.txt", nil)); !strings.Contains(text, "there is no project") {
		t.Errorf("an administrator naming no project: %s", text)
	}
}

// TestIssue3567_AnInheritedRoleAndItsRemoval: a Member of the parent project
// writes the sub-project's folder, and the call after they leave is refused.
func TestIssue3567_AnInheritedRoleAndItsRemoval(t *testing.T) {
	owner, peer, parent := team3567(t, "member")
	child := project2892(t, owner, "Warehouse move, phase two", parent)
	ref := peer.call("manage_resource", file3567(child, "plan.txt", nil))["reference"]
	owner.call("manage_project", map[string]any{"command": "remove_member", "project": parent, "email": emailPeer2892})
	refusal3567(t, peer, "manage_resource", file3567(child, "next.txt", nil))
	refusal3567(t, peer, "manage_resource", map[string]any{"action": "update", "reference": ref, "description": "x"})
	if got := peer.call("manage_resource", map[string]any{"action": "list", "scope": "project", "scope_id": child}); len(names3567(got)) != 0 {
		t.Errorf("after leaving, the folder lists %v", names3567(got))
	}
}

// TestIssue3567_AnUploadLinkEndsWithTheRole: a link its issuer asked for as a
// Member files, and stops when they become a Viewer and when they leave.
func TestIssue3567_AnUploadLinkEndsWithTheRole(t *testing.T) {
	owner, peer, project := team3567(t, "member")
	in := map[string]any{"scope": "project", "scope_id": project, "max_files": 5, "if_exists": "replace"}
	link := asString(link2639(t, peer, folder3567, "", "text/plain", 100, in)["upload_url"])
	put := func(name string) int {
		status, _ := put2639(t, link+"/"+name, bytes.NewReader([]byte("body")), 4)
		return status
	}
	if got := put("one.txt"); got >= 300 {
		t.Fatalf("a Member's link answered %d", got)
	}
	role3567(owner, project, "viewer")
	if got := put("two.txt"); got < 400 {
		t.Errorf("a Viewer's link filed a new file: %d", got)
	}
	if got := put("one.txt"); got < 400 {
		t.Errorf("a Viewer's link replaced the file it uploaded before: %d", got)
	}
	owner.call("manage_project", map[string]any{"command": "remove_member", "project": project, "email": emailPeer2892})
	if got := put("three.txt"); got < 400 {
		t.Errorf("the link of someone off the team filed a file: %d", got)
	}
	got := owner.call("manage_resource", map[string]any{"action": "list", "scope": "project", "scope_id": project})
	if !slices.Equal(names3567(got), []string{"one.txt"}) {
		t.Errorf("the folder holds %v", names3567(got))
	}
}

// TestIssue3567_EveryExportFilesThere: each export tool, and manage_asset's
// export and capture, file in the project's folder, and the second export is
// the next version of the same file.
func TestIssue3567_EveryExportFilesThere(t *testing.T) {
	c := connect(t)
	project := project2892(t, c, "Exports", "")
	purpose := "Acceptance for #3567: file an export in a project's folder."
	asset := saveAsset1787(t, c, "text/html", "<!doctype html><html><body><h1>3567</h1></body></html>")
	calls := map[string]map[string]any{
		"trino_export": {"sql": "SELECT 1 AS n", "format": "csv", "name": "acc-3567 rows"},
		"api_export":   {"connection": issue1587FixtureConn, "method": "GET", "path": "/v1/whoami", "name": "acc-3567 whoami"},
	}
	requireGraphQLUpstream(t)
	calls["graphql_export"] = map[string]any{"connection": issue1277Connect(t, c, "export-3567", nil), "query": "{ __typename }", "name": "acc-3567 graphql"}
	exts := map[string]string{"trino_export": ".csv", "api_export": ".json", "graphql_export": ".json"}
	twice := func(name, tool, filename string, args map[string]any) {
		t.Helper()
		var first map[string]any
		for version := 1; version <= 2; version++ {
			sent := map[string]any{"purpose": purpose, "resource": map[string]any{"scope": "project", "scope_id": project, "path": folder3567, "filename": filename}}
			for k, v := range args {
				sent[k] = v
			}
			landed := asMap(c.call(tool, sent)["resource"])
			if landed["scope"] != "project" || landed["scope_id"] != project || landed["version"] != float64(version) {
				t.Errorf("%s, export %d, landed as %v", name, version, landed)
			}
			if first == nil {
				first = landed
			} else if landed["resource_id"] != first["resource_id"] {
				t.Errorf("%s made a second file: %v then %v", name, first["resource_id"], landed["resource_id"])
			}
		}
	}
	for tool, args := range calls {
		twice(tool, tool, strings.ReplaceAll(tool, "_", "-")+exts[tool], args)
	}
	twice("manage_asset export", "manage_asset", "page.html", map[string]any{"action": "export", "asset_id": asset, "format": "html"})
	twice("manage_asset capture", "manage_asset", "page.png", map[string]any{"action": "capture", "asset_id": asset})
}

// TestIssue3567_ASiteServesTheFolder: a site serves files mounted from a
// project's folder, and pages from its records, and the answer to the mount
// says who opens them on each environment.
func TestIssue3567_ASiteServesTheFolder(t *testing.T) {
	s := mediaSite2591(t)
	owner := connectAs(t, keyOwner2604)
	project := project2892(t, owner, "Site files", "")
	owner.call("manage_resource", file3567(project, "note.txt", map[string]any{"path": "media-3567", "content": "from the project"}))
	owner.call("manage_resource", file3567(project, "launch.json", map[string]any{
		"path": "content-3567/posts", "content": `{"title":"Launch 3567"}`, "content_type": "application/json",
	}))
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "note": "v2", "files": []map[string]any{
		{"path": "_layouts/plain.html", "content": "{{ content }}"},
		{"path": "index.html", "content": "---\n---\n<h1>v2</h1>{% for p in site.data.posts %}<li>{{ p.title }}</li>{% endfor %}"},
	}})
	promote2602(t, s, "stage", 2)
	out := owner.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{
		{"prefix": "/files/", "scope": "project", "scope_id": project, "folder": "media-3567"},
		{"prefix": "/content/", "scope": "project", "scope_id": project, "folder": "content-3567", "content": true},
	}})
	open := map[string]string{}
	for _, r := range asList2955(out["folders_open_to"]) {
		open[asString(r["environment"])] = asString(r["open_to"])
	}
	if !strings.Contains(open["stage"], "anyone, with no sign-in, at "+publicHost2619(s, "stage")) {
		t.Errorf("the answer says stage is open to %q", open["stage"])
	}
	if dev, ok := open["dev"]; !ok || strings.Contains(dev, "anyone") {
		t.Errorf("the answer says dev is open to %q", dev)
	}
	shows2955(t, s, "/files/note.txt", "from the project")
	shows2955(t, s, "/", "<li>Launch 3567</li>")
}

// TestIssue3567_AScriptWritesWhereItsPersonCould: a Member's script exports
// into the folder; after they become a Viewer its next run is refused and
// writes nothing.
func TestIssue3567_AScriptWritesWhereItsPersonCould(t *testing.T) {
	owner, peer, project := team3567(t, "member")
	name := "acc-3567-" + unique1579()
	source := fmt.Sprintf(`
def main():
    """Files one row in the project's folder."""
    out = platform.export(
        name = "Acceptance 3567",
        rows = [{"n": 1}],
        format = "csv",
        destination = "resources",
        key = "%s/script.csv",
        scope = "project",
        scope_id = %q,
    )
    print(out["uri"])
`, folder3567, project)
	peer.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #3567.", "source": source}, nil)
	t.Cleanup(func() { _, _, _ = peer.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	if run := peer.call("run_script", map[string]any{"name": name, "wait_seconds": 120}); run["status"] != "succeeded" {
		t.Fatalf("a Member's run: %v", run)
	}
	list := map[string]any{"action": "get", "scope": "project", "scope_id": project, "path": folder3567, "filename": "script.csv"}
	before := asMap(owner.call("manage_resource", list)["resource"])
	if len(before) == 0 {
		t.Fatal("the run filed nothing in the folder")
	}
	role3567(owner, project, "viewer")
	run := peer.call("run_script", map[string]any{"name": name, "wait_seconds": 120})
	if run["status"] == "succeeded" || !strings.Contains(text2892(run), "that you cannot replace") {
		t.Errorf("a Viewer's run: %v", run)
	}
	if after := asMap(owner.call("manage_resource", list)["resource"]); after["updated_at"] != before["updated_at"] {
		t.Errorf("the refused run changed the file: %v then %v", before["updated_at"], after["updated_at"])
	}
}

// TestIssue3567_TheProjectNamesItsFolder: get's resources_folder is what the
// next manage_resource call takes as it is, and counts what is there.
func TestIssue3567_TheProjectNamesItsFolder(t *testing.T) {
	_, peer, project := team3567(t, "member")
	folder := func() map[string]any {
		return asMap(peer.call("manage_project", map[string]any{"command": "get", "project": project})["resources_folder"])
	}
	got := folder()
	if got["files"] != float64(0) {
		t.Errorf("a new project's folder holds %v files", got["files"])
	}
	peer.call("manage_resource", file3567(project, "plan.txt", map[string]any{"scope": got["scope"], "scope_id": got["scope_id"]}))
	if got = folder(); got["files"] != float64(1) {
		t.Errorf("after one file the folder holds %v", got["files"])
	}
}
