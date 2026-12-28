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

// Issue #3661: what other people shared with a person, in one list. GET
// /api/v1/portal/shared-items lists assets, collections, files and prompts by
// the time of the share, each once, with who shared it, what the person may do
// and whether they opened it. A share that was revoked is gone from the answer,
// and a person from outside is told of no prompt.
//
// Wire forms: GET /api/v1/portal/shared-items with kind absent, once and
// repeated, unopened as true and limit as a number, all in the query; the
// shares are JSON objects of strings; an open is POST /api/v1/portal/recents
// with a JSON object {kind, id} of strings.

const shared3661 = "/api/v1/portal/shared-items"

// world3661 is one item of each kind, made by an administrator, by kind.
type world3661 struct {
	ids, names, paths map[string]string
}

func newWorld3661(t *testing.T, admin *client) world3661 {
	t.Helper()
	stamp := fmt.Sprint(time.Now().UnixNano())
	w := world3661{ids: map[string]string{}, paths: map[string]string{}, names: map[string]string{}}
	add := func(kind, id, name, path string) {
		if id == "" {
			t.Fatalf("making the %s answered no id", kind)
		}
		w.ids[kind], w.names[kind], w.paths[kind] = id, name, path+id
	}
	id, name := asset2907(t, admin, "3661")
	add("asset", id, name, "/api/v1/portal/assets/")

	name = "acc-3661 collection " + stamp
	status, coll := admin.rest(http.MethodPost, "/api/v1/portal/collections", jsonBody(t, map[string]any{"name": name, "description": "Acceptance #3661."}))
	if !succeeded(status) {
		t.Fatalf("making the collection: %d %v", status, coll)
	}
	add("collection", asString(coll["id"]), name, "/api/v1/portal/collections/")
	t.Cleanup(func() { admin.rest(http.MethodDelete, w.paths["collection"], http.NoBody) })

	file := issue2257Upload(t, admin, "user", "", "acc-3661-"+stamp)
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/resources/"+file, http.NoBody) })
	_, got := admin.rest(http.MethodGet, "/api/v1/resources/"+file, http.NoBody)
	add("file", file, asString(got["display_name"]), "/api/v1/resources/")

	name = "acc-3661-" + stamp
	prompt := admin.call("manage_prompt", map[string]any{"command": "create", "name": name, "content": "Acceptance #3661", "description": "Acceptance #3661"})
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_prompt", map[string]any{"command": "delete", "name": name}) })
	add("prompt", asString(prompt["id"]), name, "/api/v1/portal/prompts/")
	return w
}

// share shares the item of the kind, and returns the share's id.
func (w world3661) share(t *testing.T, admin *client, kind string, with map[string]any) string {
	t.Helper()
	status, out := admin.rest(http.MethodPost, w.paths[kind]+"/shares", jsonBody(t, with))
	if !succeeded(status) {
		t.Fatalf("sharing the %s: %d %v", kind, status, out)
	}
	if share, ok := out["share"].(map[string]any); ok {
		return asString(share["id"])
	}
	return asString(out["id"])
}

// listed is the items of w in an answer, in its order.
func (w world3661) listed(t *testing.T, status int, out map[string]any) []map[string]any {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("reading what is shared: %d %v", status, out)
	}
	if _, ok := out["items"].([]any); !ok {
		t.Fatalf("items is %v; want a list, never null", out["items"])
	}
	var mine []map[string]any
	for _, it := range asList(out["items"]) {
		if w.ids[asString(it["kind"])] == it["id"] {
			mine = append(mine, it)
		}
	}
	return mine
}

func kinds3661(items []map[string]any) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, asString(it["kind"]))
	}
	return out
}

// TestIssue3661_FourKindsInTheOrderTheyWereShared: an asset with their persona,
// then a collection, a file and a prompt with their address. The last shared is
// first; a second share of the asset brings it to the top, once; opening it
// takes New away; a revoked share takes the item and its name out.
func TestIssue3661_FourKindsInTheOrderTheyWereShared(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "shared-3661", map[string]any{})
	person := newPerson2290(t, admin, p, "shared3661")
	other := newPerson2290(t, admin, newPersona2290(t, admin, "other-3661", map[string]any{}), "other3661")
	w := newWorld3661(t, admin)
	read := func(who externalSession, query string) ([]map[string]any, string) {
		t.Helper()
		status, out := who.do(t, http.MethodGet, shared3661+"?limit=50"+query, nil)
		return w.listed(t, status, out), asJSON(out)
	}

	if items, _ := read(person, ""); len(items) != 0 {
		t.Fatalf("before anything was shared: %v", items)
	}
	w.share(t, admin, "asset", map[string]any{"shared_with_persona": p.name, "permission": "viewer"})
	w.share(t, admin, "collection", map[string]any{"shared_with_email": person.email, "permission": "editor"})
	fileShare := w.share(t, admin, "file", map[string]any{"shared_with_email": person.email, "permission": "viewer", "notify": false})
	w.share(t, admin, "prompt", map[string]any{"shared_with_email": person.email, "permission": "viewer"})

	items, _ := read(person, "")
	if got := kinds3661(items); !slices.Equal(got, []string{"prompt", "file", "collection", "asset"}) {
		t.Fatalf("listed %v; want the last shared first", got)
	}
	for _, it := range items {
		kind := asString(it["kind"])
		may := map[bool]string{true: "editor", false: "viewer"}[kind == "collection"]
		if it["new"] != true || it["shared_by"] != devAdminEmail2907 || it["permission"] != may || it["name"] != w.names[kind] || asString(it["shared_at"]) == "" {
			t.Errorf("the %s: %v; want its name, who shared it, that they are a %s, and that it is new", kind, it, may)
		}
	}
	if items, _ := read(person, "&kind=file&kind=collection"); !slices.Equal(kinds3661(items), []string{"file", "collection"}) {
		t.Errorf("files and collections: %v", kinds3661(items))
	}
	if status, _ := person.do(t, http.MethodGet, shared3661+"?kind=site", nil); status != http.StatusBadRequest {
		t.Errorf("a kind there is not answered %d; want 400", status)
	}

	// Shared with somebody else, it is nobody's business.
	if items, raw := read(other, ""); len(items) != 0 || strings.Contains(raw, w.names["asset"]) {
		t.Errorf("another person is told of %v", items)
	}
	// Who shared it did not share it with themselves.
	if status, out := admin.rest(http.MethodGet, shared3661+"?limit=200", http.NoBody); len(w.listed(t, status, out)) != 0 {
		t.Errorf("the administrator is told that their own items are shared with them")
	}

	w.share(t, admin, "asset", map[string]any{"shared_with_email": person.email, "permission": "viewer"})
	if items, _ := read(person, ""); !slices.Equal(kinds3661(items), []string{"asset", "prompt", "file", "collection"}) {
		t.Errorf("after the asset was shared again: %v; want it once, first", kinds3661(items))
	}

	for _, kind := range []string{"asset", "file", "prompt"} {
		if status, out := person.do(t, http.MethodPost, "/api/v1/portal/recents", map[string]any{"kind": kind, "id": w.ids[kind]}); !succeeded(status) {
			t.Fatalf("opening the %s: %d %v", kind, status, out)
		}
	}
	if items, _ := read(person, "&unopened=true"); !slices.Equal(kinds3661(items), []string{"collection"}) {
		t.Errorf("not opened: %v; want the collection alone", kinds3661(items))
	}
	if items, _ := read(person, ""); len(items) != 4 {
		t.Errorf("after opening three: %v; want all four still listed", kinds3661(items))
	}

	if status, out := admin.rest(http.MethodDelete, w.paths["file"]+"/shares/"+fileShare, http.NoBody); !succeeded(status) {
		t.Fatalf("ending the share: %d %v", status, out)
	}
	if items, raw := read(person, ""); slices.Contains(kinds3661(items), "file") || strings.Contains(raw, w.ids["file"]) || strings.Contains(raw, w.names["file"]) {
		t.Errorf("a file whose share was revoked is still in the answer: %s", firstRunes(raw, 600))
	}
}

// TestIssue3661_APersonFromOutsideIsToldOfNoPrompt: what is shared with them is
// listed as theirs to view, and a prompt shared with them neither listed nor
// answered when they ask for prompts by name.
func TestIssue3661_APersonFromOutsideIsToldOfNoPrompt(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "out-3661", map[string]any{"external": true})
	person := newPerson2290(t, admin, p, "out3661")
	w := newWorld3661(t, admin)
	for _, kind := range []string{"asset", "file", "collection"} {
		w.share(t, admin, kind, map[string]any{"shared_with_email": person.email, "permission": "viewer"})
	}
	// The platform may refuse to share a prompt with them, which is as good.
	admin.rest(http.MethodPost, w.paths["prompt"]+"/shares", jsonBody(t, map[string]any{"shared_with_email": person.email, "permission": "viewer"}))

	status, out := person.do(t, http.MethodGet, shared3661+"?limit=50", nil)
	items := w.listed(t, status, out)
	if !slices.Equal(kinds3661(items), []string{"collection", "file", "asset"}) {
		t.Errorf("listed %v; want the collection, the file and the asset", kinds3661(items))
	}
	for _, it := range items {
		if it["permission"] != "viewer" {
			t.Errorf("the %s reads %v; want viewer", it["kind"], it["permission"])
		}
	}
	if raw := asJSON(out); strings.Contains(raw, w.ids["prompt"]) || strings.Contains(raw, `"`+w.names["prompt"]+`"`) {
		t.Errorf("the prompt is named to a person from outside: %s", firstRunes(raw, 600))
	}
	status, out = person.do(t, http.MethodGet, shared3661+"?kind=prompt", nil)
	if list, _ := out["items"].([]any); status != http.StatusOK || list == nil || len(list) != 0 {
		t.Errorf("asking for prompts answered %d %v; want an empty list", status, out)
	}
}
