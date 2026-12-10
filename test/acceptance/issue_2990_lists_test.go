//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2990, the agent's half: each kind's list tool takes a
// project filter, so an agent sees what a list page filtered to a project
// shows. project narrows the list to the items of its kind linked to that
// project, include_sub_projects adds every sub-project's, an item the caller
// cannot open stays out because the list's own read rule still applies, and a
// project the caller cannot open is refused as not found.
//
// Wire forms: manage_asset (list, list_collections), manage_script list,
// manage_application list, manage_site list and manage_prompt list take
// project as a string and include_sub_projects as a JSON boolean, one form
// each, sent as literal tools/call params. POST
// /api/v1/portal/projects/{id}/links takes a JSON object of strings; GET
// /api/v1/portal/project-counts takes kind and sub in the query.

// filed2990 is one item of a kind: the id a project link holds and the text a
// list answer carries for it.
type filed2990 struct {
	kind, link, shows string
}

// list2990 is one kind's list tool call.
type list2990 struct {
	tool, key string
	args      map[string]any
}

// lists2990 is each kind's list tool, keyed by the project link kind, with
// the key its answer lists the items under.
var lists2990 = map[string]list2990{
	"asset":       {"manage_asset", "assets", map[string]any{"action": "list", "limit": 200}},
	"collection":  {"manage_asset", "collections", map[string]any{"action": "list_collections", "limit": 200}},
	"automation":  {"manage_script", "scripts", map[string]any{"command": "list", "limit": 200}},
	"application": {"manage_application", "applications", map[string]any{"command": "list"}},
	"site":        {"manage_site", "sites", map[string]any{"command": "list", "limit": 200}},
	"prompt":      {"manage_prompt", "prompts", map[string]any{"command": "list"}},
}

// listed2990 is the text of kind's list as c, narrowed by the extra params.
func listed2990(t *testing.T, c *client, kind string, extra map[string]any) string {
	t.Helper()
	return asJSON(listOf2990(t, c, kind, extra))
}

// listOf2990 is kind's list answer as c, narrowed by the extra params.
func listOf2990(t *testing.T, c *client, kind string, extra map[string]any) map[string]any {
	t.Helper()
	l := lists2990[kind]
	args := map[string]any{}
	for k, v := range l.args {
		args[k] = v
	}
	for k, v := range extra {
		args[k] = v
	}
	return c.call(l.tool, args)
}

// fixtures2990 makes one item of every listed kind as admin and returns them.
func fixtures2990(t *testing.T, admin *client, label string) []filed2990 {
	t.Helper()
	u := unique1579()
	asset := saveAsset1787(t, admin, "text/markdown", "# Acceptance 2990 "+label+" "+u)
	coll := asString(admin.call("manage_asset", map[string]any{"action": "create_collection", "name": "acc-2990-" + label + "-" + u, "description": "Acceptance #2990."})["collection_id"])
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_asset", map[string]any{"action": "delete_collection", "collection_id": coll})
	})
	script := endpointName("acc-2990-" + label)
	admin.saveScript(map[string]any{"command": "create", "name": script, "source": "def main():\n    \"\"\"Acceptance 2990.\"\"\"\n    return {\"ok\": True}\n"}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": script}) })
	scriptID := asString(admin.call("manage_script", map[string]any{"command": "get", "name": script})["id"])
	app := "acc-2990-" + label + "-" + u
	admin.call("manage_application", map[string]any{"command": "create", "name": app, "description": "Acceptance 2990"})
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": app})
	})
	st := "acc2990" + label + u
	admin.call("manage_site", map[string]any{"command": "create", "name": st, "description": "Acceptance 2990"})
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_site", map[string]any{"command": "delete", "site": st}) })
	promptName := "acceptance-2990-" + label + "-" + u
	promptID := asString(admin.call("manage_prompt", map[string]any{
		"command": "create", "name": promptName, "display_name": "Acceptance 2990 " + label,
		"description": "Acceptance 2990 fixture.", "content": "Draft the release note.", "scope": "personal",
	})["id"])
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_prompt", map[string]any{"command": "delete", "name": promptName})
	})
	for what, id := range map[string]string{"collection": coll, "automation": scriptID, "prompt": promptID} {
		if id == "" {
			t.Fatalf("the %s fixture answered no id", what)
		}
	}
	return []filed2990{
		{"asset", asset, asset},
		{"collection", coll, coll},
		{"automation", scriptID, script},
		{"application", app, app},
		{"site", st, st},
		{"prompt", promptID, promptID},
	}
}

// link2990 links item to project as c.
func link2990(t *testing.T, c *client, project string, item filed2990) {
	t.Helper()
	status, out := c.rest(http.MethodPost, "/api/v1/portal/projects/"+project+"/links", jsonBody(t, map[string]any{"kind": item.kind, "item": item.link}))
	if status/100 != 2 {
		t.Fatalf("linking the %s %s: %d %v", item.kind, item.link, status, out)
	}
}

func TestIssue2990_EachListToolNarrowsToAProject(t *testing.T) {
	admin := connect(t)
	parent := project2892(t, admin, "Acme lists", "")
	child := project2892(t, admin, "Acme lists booking", parent)
	filed := fixtures2990(t, admin, "in")
	loose := fixtures2990(t, admin, "out")
	for _, it := range filed {
		link2990(t, admin, child, it)
	}
	// The Project filter's counts: each project's items of a kind the reader
	// can open, the parent's including its sub-project's unless sub=0.
	for _, it := range filed {
		for _, sub := range []string{"", "&sub=0"} {
			status, out := admin.rest(http.MethodGet, "/api/v1/portal/project-counts?kind="+it.kind+sub, nil)
			counts, _ := out["counts"].(map[string]any)
			wantParent := 1.0
			if sub != "" {
				wantParent = 0
			}
			if status != http.StatusOK || counts[child] != 1.0 || counts[parent] != wantParent {
				t.Errorf("project-counts %s%s: %d, child %v and parent %v, want 1 and %v", it.kind, sub, status, counts[child], counts[parent], wantParent)
			}
		}
	}
	for i, it := range filed {
		t.Run(it.kind, func(t *testing.T) {
			out := loose[i]
			whole := listed2990(t, admin, it.kind, nil)
			if !strings.Contains(whole, it.shows) || !strings.Contains(whole, out.shows) {
				t.Fatalf("the unfiltered %s list does not hold both fixtures: %s", it.kind, firstRunes(whole, 400))
			}
			got := listed2990(t, admin, it.kind, map[string]any{"project": child})
			if !strings.Contains(got, it.shows) || strings.Contains(got, out.shows) {
				t.Errorf("the %s list filtered to the project: want %s and not %s: %s", it.kind, it.shows, out.shows, firstRunes(got, 400))
			}
			got = listed2990(t, admin, it.kind, map[string]any{"project": parent, "include_sub_projects": true})
			if !strings.Contains(got, it.shows) || strings.Contains(got, out.shows) {
				t.Errorf("the %s list filtered to the parent with its sub-projects: want %s and not %s: %s", it.kind, it.shows, out.shows, firstRunes(got, 400))
			}
			got = listed2990(t, admin, it.kind, map[string]any{"project": parent, "include_sub_projects": false})
			if strings.Contains(got, it.shows) || strings.Contains(got, out.shows) {
				t.Errorf("the %s list filtered to the parent alone lists a sub-project's item or one in no project: %s", it.kind, firstRunes(got, 400))
			}
		})
	}
}

func TestIssue2990_AListFilterKeepsEachListsReadRule(t *testing.T) {
	admin := connect(t)
	peer := connectAs(t, keyPeer2892)
	id := project2892(t, admin, "Acme shared", "")
	asset := saveAsset1787(t, admin, "text/markdown", "# Acceptance 2990 admin's "+unique1579())
	own := saveAsset1787(t, peer, "text/markdown", "# Acceptance 2990 peer's "+unique1579())

	// Not on the team: the project is refused as manage_project get refuses it.
	_, text, err := peer.callRaw("manage_asset", map[string]any{"action": "list", "project": id})
	if err == nil && !strings.Contains(text, "that you are on the team of") {
		t.Fatalf("someone not on the project listed its assets: %s", firstRunes(text, 300))
	}

	// On the team: the project's assets the peer can open, and no other.
	admin.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "member"})
	link2990(t, admin, id, filed2990{kind: "asset", link: asset})
	link2990(t, peer, id, filed2990{kind: "asset", link: own})
	got := listed2990(t, peer, "asset", map[string]any{"project": id})
	if !strings.Contains(got, own) {
		t.Errorf("the peer's own asset in the project is not listed: %s", firstRunes(got, 400))
	}
	if strings.Contains(got, asset) {
		t.Errorf("an asset in the project the peer cannot open is listed: %s", firstRunes(got, 400))
	}
}

func TestIssue2990_AProjectWithNothingOfAKindListsNothing(t *testing.T) {
	admin := connect(t)
	id := project2892(t, admin, "Acme empty", "")
	for kind, l := range lists2990 {
		got := listOf2990(t, admin, kind, map[string]any{"project": id})
		items, ok := got[l.key].([]any)
		if !ok || len(items) != 0 {
			t.Errorf("the %s list of a project with nothing linked answered %s, want an empty %s", kind, firstRunes(asJSON(got), 300), l.key)
		}
	}
}
