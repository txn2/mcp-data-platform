//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Issue #3000 item 1: a project linking 68 items took 5.2 s to open,
// because its read resolved every linked item on its own, one kind after
// another, read the reader's connection list once per connection link,
// listed every project the reader sees to find two of them, and worked out
// what the linked work uses before answering. The criterion is the page's
// own read, GET /api/v1/portal/projects/{id}, on a project of the same
// shape (68 links across seven kinds), answering within one second for an
// administrator and for a member of its team; what the work uses arrives in
// its own request
// (GET /api/v1/portal/projects/{id}/uses) and is checked to answer too.
// The second criterion is the equivalence the faster read keeps for an
// administrator, the Lead and a Member.
//
// Wire forms: manage_project's command, project, kind, item, email, role,
// other and label are strings and items is an array of objects of strings;
// manage_asset's action and asset_id are strings; save_asset's,
// manage_script's, manage_prompt's and manage_resource's arguments are
// strings (manage_resource's tags an array of strings); the collection save
// is an admin REST body of strings; the project reads are GETs with no body.
// Each is sent as literal params.

// project3000Links is the shape the ticket measured: 68 links, seven kinds.
var project3000Links = map[string]int{ //nolint:gochecknoglobals // the fixture's shape
	"asset": 20, "automation": 10, "collection": 8, "resource": 8, "resource_folder": 10, "prompt": 8, "connection": 4,
}

// seed3000 builds the project as owner and returns its id; peer is a
// Member of its team.
func seed3000(t *testing.T, owner *client) string {
	t.Helper()
	project := project2892(t, owner, "Speed", "")
	owner.call("manage_project", map[string]any{"command": "set_member", "project": project, "email": emailPeer2892, "role": "member"})
	stamp := unique1579()
	var items []any
	add := func(kind, item string) { items = append(items, map[string]any{"kind": kind, "item": item}) }
	for i := range project3000Links["asset"] {
		add("asset", asset3002(t, owner, fmt.Sprintf("speed %d", i)))
	}
	for i := range project3000Links["automation"] {
		name := endpointName(fmt.Sprintf("acc-3000-%d", i))
		owner.saveScript(map[string]any{"command": "create", "name": name, "source": issue2434Tick}, nil)
		t.Cleanup(func() { _, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
		add("automation", name)
	}
	for i := range project3000Links["collection"] {
		status, out := owner.rest(http.MethodPost, "/api/v1/portal/collections",
			jsonBody(t, map[string]any{"name": fmt.Sprintf("acc-3000 %s %d", stamp, i), "description": "Acceptance #3000"}))
		id, _ := out["id"].(string)
		if status >= 300 || id == "" {
			t.Fatalf("saving a collection answered %d: %v", status, out)
		}
		t.Cleanup(func() { owner.rest(http.MethodDelete, "/api/v1/portal/collections/"+id, http.NoBody) })
		add("collection", id)
	}
	for i := range project3000Links["resource"] {
		out := owner.call("manage_resource", map[string]any{
			"action": "create", "filename": fmt.Sprintf("speed-%d.txt", i), "display_name": fmt.Sprintf("acc-3000 %s %d", stamp, i),
			"path": "acc-3000", "description": "Acceptance #3000", "content": "acc-3000", "content_type": "text/plain",
			"tags": []any{"acc-3000"},
		})
		id, _ := out["resource_id"].(string)
		if id == "" {
			t.Fatalf("manage_resource create answered no resource_id: %v", out)
		}
		t.Cleanup(func() { owner.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
		add("resource", id)
	}
	for i := range project3000Links["resource_folder"] {
		add("resource_folder", fmt.Sprintf("global/acc-3000/%s/%d", stamp, i))
	}
	for i := range project3000Links["prompt"] {
		name := fmt.Sprintf("acc-3000-%s-%d", strings.ToLower(stamp), i)
		out := owner.call("manage_prompt", map[string]any{"command": "create", "name": name, "content": "Acceptance #3000", "description": "Acceptance #3000"})
		t.Cleanup(func() { _, _, _ = owner.callRaw("manage_prompt", map[string]any{"command": "delete", "name": name}) })
		id, _ := out["id"].(string)
		if id == "" {
			t.Fatalf("manage_prompt create answered no id: %v", out)
		}
		add("prompt", id)
	}
	for _, conn := range connections3000(t, owner, project3000Links["connection"]) {
		add("connection", conn)
	}
	out := owner.call("manage_project", map[string]any{"command": "link", "project": project, "items": items})
	if applied, _ := out["applied"].([]any); len(applied) != 68 {
		t.Fatalf("seeding linked %d of 68 items: %v", len(applied), out["skipped"])
	}
	return project
}

// connections3000 is n connections the owner reaches, each by kind and name.
func connections3000(t *testing.T, c *client, n int) []string {
	t.Helper()
	out := c.call("list_connections", map[string]any{})
	list, _ := out["connections"].([]any)
	var got []string
	for _, raw := range list {
		conn, _ := raw.(map[string]any)
		if kind, name := fmt.Sprint(conn["kind"]), fmt.Sprint(conn["name"]); kind != "" && name != "" {
			got = append(got, kind+"/"+name)
		}
	}
	if len(got) < n {
		t.Fatalf("the owner reaches %d connections, want %d: %v", len(got), n, out)
	}
	return got[:n]
}

// timeRead3000 is the median of five reads of path, after one to warm.
func timeRead3000(t *testing.T, c *client, path string) time.Duration {
	t.Helper()
	var took []time.Duration
	for i := range 6 {
		start := time.Now()
		status, out := c.rest(http.MethodGet, path, http.NoBody)
		d := time.Since(start)
		if status != http.StatusOK {
			t.Fatalf("GET %s answered %d: %v", path, status, out)
		}
		if i > 0 {
			took = append(took, d)
		}
	}
	slices.Sort(took)
	return took[len(took)/2]
}

// TestIssue3000_AProjectOf68LinksOpensWithinASecond: the page's read
// answers within one second for an administrator and for a Member, and
// the uses arrive in their own request.
func TestIssue3000_AProjectOf68LinksOpensWithinASecond(t *testing.T) {
	admin, owner, peer := connect(t), connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	project := seed3000(t, owner)
	readers := map[string]*client{"administrator": admin, "member": peer}
	for who, c := range readers {
		read := timeRead3000(t, c, "/api/v1/portal/projects/"+project)
		t.Logf("timing %s: project read %v (median of 5)", who, read)
		if read > time.Second {
			t.Errorf("the project read took %v for the %s, want at most 1s", read, who)
		}
	}
	for who, c := range readers {
		t.Logf("timing %s: uses %v (median of 5)", who, timeRead3000(t, c, "/api/v1/portal/projects/"+project+"/uses"))
	}
}

// count3000 is how many links a project read names and how many it counts
// as ones the reader may not open, over every kind.
func count3000(view map[string]any) (named, hidden int) {
	items, _ := view["items"].(map[string]any)
	for _, list := range items {
		l, _ := list.([]any)
		named += len(l)
	}
	counts, _ := view["items_hidden"].(map[string]any)
	for _, n := range counts {
		f, _ := n.(float64)
		hidden += int(f)
	}
	return named, hidden
}

// refIDs3000 is the ids of a list of project references in a read.
func refIDs3000(view map[string]any, key string) []string {
	list, _ := view[key].([]any)
	out := []string{}
	for _, raw := range list {
		ref, _ := raw.(map[string]any)
		out = append(out, fmt.Sprint(ref["id"]))
	}
	return out
}

// TestIssue3000_EachReaderSeesWhatTheyOpenAndTheRestCounted is the
// equivalence the faster read keeps, for an administrator, the project's
// Lead and a Member: every link is either named or counted, never both and
// never lost; the page's read carries no uses and the uses route answers
// what manage_project get carries; a deleted asset is counted, not named;
// the sub-project and related projects are the ones each reader sees.
func TestIssue3000_EachReaderSeesWhatTheyOpenAndTheRestCounted(t *testing.T) {
	admin, owner, peer := connect(t), connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	project := seed3000(t, owner)
	child := project2892(t, owner, "Speed child", project)
	other := project2892(t, owner, "Speed related", "")
	owner.call("manage_project", map[string]any{"command": "relate", "project": project, "other": other, "label": "same client"})
	path := "/api/v1/portal/projects/" + project

	readers := []struct {
		who     string
		c       *client
		named   int
		related []string
	}{
		{"administrator", admin, 68, []string{other}},
		{"lead", owner, 68, []string{other}},
		{"member", peer, -1, []string{}}, // the Lead's assets are not shared with the Member
	}
	for _, r := range readers {
		status, view := r.c.rest(http.MethodGet, path, http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("%s: GET %s answered %d: %v", r.who, path, status, view)
		}
		named, hidden := count3000(view)
		t.Logf("%s: %d links named, %d counted", r.who, named, hidden)
		if named+hidden != 68 {
			t.Errorf("%s: %d named and %d counted, want the 68 links accounted for", r.who, named, hidden)
		}
		if r.named >= 0 && named != r.named {
			t.Errorf("%s: %d links named, want %d", r.who, named, r.named)
		}
		if r.named < 0 && hidden == 0 {
			t.Errorf("%s: nothing counted, want the Lead's unshared assets counted", r.who)
		}
		if _, carried := view["uses"]; carried {
			t.Errorf("%s: the page read carries uses, want them from their own route", r.who)
		}
		if got := refIDs3000(view, "children"); !slices.Equal(got, []string{child}) {
			t.Errorf("%s: children %v, want [%s]", r.who, got, child)
		}
		if got := refIDs3000(view, "sub_projects"); !slices.Equal(got, []string{child}) {
			t.Errorf("%s: sub-projects %v, want [%s]", r.who, got, child)
		}
		if got := refIDs3000(view, "related"); !slices.Equal(got, r.related) {
			t.Errorf("%s: related %v, want %v", r.who, got, r.related)
		}

		status, uses := r.c.rest(http.MethodGet, path+"/uses", http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("%s: GET %s/uses answered %d: %v", r.who, path, status, uses)
		}
		if _, ok := uses["unlinked"].([]any); !ok {
			t.Errorf("%s: uses has no unlinked list: %v", r.who, uses)
		}
		got := r.c.call("manage_project", map[string]any{"command": "get", "project": project})
		if fmt.Sprint(got["uses"]) != fmt.Sprint(uses) {
			t.Errorf("%s: the uses route answered %v, manage_project get carries %v", r.who, uses, got["uses"])
		}
	}

	status, view := admin.rest(http.MethodGet, path, http.NoBody)
	items, _ := view["items"].(map[string]any)
	assets, _ := items["asset"].([]any)
	if status != http.StatusOK || len(assets) == 0 {
		t.Fatalf("the administrator's read names no asset: %d %v", status, view)
	}
	gone := fmt.Sprint(assets[0].(map[string]any)["id"])
	owner.call("manage_asset", map[string]any{"action": "delete", "asset_id": gone})
	_, view = admin.rest(http.MethodGet, path, http.NoBody)
	items, _ = view["items"].(map[string]any)
	assets, _ = items["asset"].([]any)
	for _, raw := range assets {
		if fmt.Sprint(raw.(map[string]any)["id"]) == gone {
			t.Errorf("the deleted asset %s is still named", gone)
		}
	}
	counts, _ := view["items_hidden"].(map[string]any)
	if n, _ := counts["asset"].(float64); n != 1 || len(assets) != 19 {
		t.Errorf("after deleting one asset: %d named and %v counted, want 19 and 1", len(assets), counts["asset"])
	}
}
