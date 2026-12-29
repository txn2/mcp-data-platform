//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3588: a project, a site, an application and a collection are
// found by their names in the portal and through search, by who can open them and
// by nobody else, on the search after a change, and while nothing is embedded.
//
// Wire forms: manage_project, manage_site and manage_application take command,
// name, description and the like as strings; POST /api/v1/portal/collections
// takes name and description as strings; search takes intent and purpose as
// strings, sources as a list of strings and limit as a number; fetch takes
// reference as a string; the portal's search takes q, by, limit and sources in the
// query string.

// things3588 is one thing of each kind under an invented word.
type things3588 struct {
	word, domain, number           string
	owner, admin                   *client
	project, site, app, collection string
	// want is each as its source and id, by source.
	want map[string]string
}

// word3588 is an invented word: its first four letters are its own too.
func word3588() string {
	s := name3188()
	s = strings.TrimSuffix(strings.TrimPrefix(s, "Quill"), "mark")
	runes := []rune(s)
	slices.Reverse(runes) // the digits that differ come first
	return strings.ToUpper(string(runes[:1])) + string(runes[1:])
}

func newThings3588(t *testing.T) *things3588 {
	t.Helper()
	k := &things3588{word: word3588(), owner: connectAs(t, keyOwner2892), admin: connect(t)}
	slug := strings.ToLower(k.word)
	k.project = asString(k.owner.call("manage_project", map[string]any{"command": "create", "name": k.word + " Street", "description": "Acceptance #3588"})["id"])
	t.Cleanup(func() {
		_, _, _ = k.owner.callRaw("manage_project", map[string]any{"command": "delete", "project": k.project})
	})
	item := k.owner.call("manage_project", map[string]any{"command": "work_create", "project": k.project, "title": "Order the tills"})
	made, _ := item["work_item"].(map[string]any)
	k.number = asString(made["reference"])

	k.site = slug + "-shop"
	k.owner.call("manage_site", map[string]any{"command": "create", "name": k.site, "description": "Acceptance 3588"})
	t.Cleanup(func() { _, _, _ = k.admin.callRaw("manage_site", map[string]any{"command": "delete", "site": k.site}) })
	k.domain = "www-" + unique1579() + ".example.test"
	k.admin.call("manage_site", map[string]any{"command": "add_domain", "hostname": k.domain, "site": k.site, "environment": "prod"})

	k.app = slug + "-orders"
	k.admin.call("manage_application", map[string]any{"command": "create", "name": k.app, "description": "Acceptance #3588."})
	t.Cleanup(func() {
		_, _, _ = k.admin.callRaw("manage_application", map[string]any{"command": "delete", "name": k.app})
	})

	status, out := k.owner.rest(http.MethodPost, "/api/v1/portal/collections", jsonBody(t, map[string]any{"name": k.word + " Plans", "description": "Acceptance #3588"}))
	k.collection = asString(out["id"])
	if !succeeded(status) || k.collection == "" || k.project == "" || k.number == "" {
		t.Fatalf("the fixture: %d %v, project %q, work item %q", status, out, k.project, k.number)
	}
	t.Cleanup(func() { k.owner.rest(http.MethodDelete, "/api/v1/portal/collections/"+k.collection, http.NoBody) })
	k.want = map[string]string{"projects": k.project, "sites": k.site, "applications": k.app, "collections": k.collection}
	return k
}

// both is what c finds in the portal, by words and in full, and with the tool,
// each as its sources and ids.
func (k *things3588) both(t *testing.T, c *client, words string) map[string][]string {
	t.Helper()
	first, _ := found3698(t, c, words, "&by=words")
	full, _ := found3698(t, c, words, "")
	out := c.call("search", map[string]any{"intent": words, "limit": 50, "purpose": "Acceptance #3588: find it by its name."})
	hits := []string{}
	for _, g := range listOf(out, "groups") {
		for _, h := range listOf(g, "hits") {
			hits = append(hits, asString(h["source"])+" "+asString(h["ref"]))
		}
	}
	return map[string][]string{"the portal by words": first.refs(), "the portal": full.refs(), "search": hits}
}

// TestIssue3588_EachKindIsFoundByItsName: by the full name, by one word of it and
// by the first four letters of a word, and a result opens its page and is read by
// its reference.
func TestIssue3588_EachKindIsFoundByItsName(t *testing.T) {
	k := newThings3588(t)
	names := map[string]string{"projects": k.word + " Street", "sites": k.site, "applications": k.app, "collections": k.word + " Plans"}
	for source, id := range k.want {
		for _, words := range []string{names[source], k.word, k.word[:4]} {
			for where, hits := range k.both(t, k.owner, words) {
				if !slices.Contains(hits, source+" "+id) {
					t.Errorf("%s: %q does not find %s %s: %v", where, words, source, id, hits)
				}
			}
		}
	}
	for source, id := range map[string]string{"sites": k.domain, "work": k.number} {
		hits, _ := found3698(t, k.owner, id, "")
		if !slices.ContainsFunc(hits.refs(), func(h string) bool { return strings.HasPrefix(h, source+" ") }) {
			t.Errorf("%s does not find it among %s: %v", id, source, hits.refs())
		}
	}
	for ref, title := range map[string]string{
		"project:" + k.project: k.word + " Street", "site:" + k.site: k.site, "application:" + k.app: k.app, "collection:" + k.collection: k.word + " Plans",
	} {
		if text := text2892(k.owner.call("fetch", map[string]any{"reference": "mcp:" + ref, "purpose": "Acceptance #3588: read it."})); !strings.Contains(text, title) || !strings.Contains(text, "/portal/") {
			t.Errorf("fetch of %s: %s", ref, text)
		}
	}
}

// TestIssue3588_NothingIsSaidToWhoCannotOpenIt: a person on no team, one taken off
// it and one of an external persona get no result, no count and no hint.
func TestIssue3588_NothingIsSaidToWhoCannotOpenIt(t *testing.T) {
	k := newThings3588(t)
	peer := connectAs(t, keyPeer2892)
	member := func(command string) {
		args := map[string]any{"command": command, "project": k.project, "email": emailPeer2892}
		if command == "set_member" {
			args["role"] = "member"
		}
		k.owner.call("manage_project", args)
	}
	nothing := func(when string) {
		t.Helper()
		for where, hits := range k.both(t, peer, k.word) {
			for _, source := range []string{"projects", "sites", "collections", "work"} {
				if slices.ContainsFunc(hits, func(h string) bool { return strings.HasPrefix(h, source+" ") }) {
					t.Errorf("%s, %s: %v", when, where, hits)
				}
			}
		}
		a, _ := found3698(t, peer, k.word, "")
		for _, c := range a.Coverage {
			if c.Source == "projects" || c.Source == "sites" || c.Source == "collections" {
				t.Errorf("%s: %s are counted", when, c.Source)
			}
		}
		for _, ref := range []string{"project:" + k.project, "site:" + k.site, "collection:" + k.collection} {
			if _, text, _ := peer.callRaw("fetch", map[string]any{"reference": "mcp:" + ref, "purpose": "Acceptance #3588: read it."}); strings.Contains(text, k.word+" ") || strings.Contains(text, "Acceptance 3588") {
				t.Errorf("%s: fetch of %s answered %s", when, ref, text)
			}
		}
	}
	nothing("on no team")
	member("set_member")
	if hits := k.both(t, peer, k.word)["the portal"]; !slices.Contains(hits, "projects "+k.project) {
		t.Errorf("a member does not find the project: %v", hits)
	}
	member("remove_member")
	nothing("taken off the team")

	_, _, client := issue2257ExternalAccount(t, k.admin, "acc3588", map[string]any{"portal": map[string]any{"search": true}})
	// An external persona's people have no search in the portal; a deployment
	// that gives it to them tells them nothing.
	status, out := client.do(t, http.MethodGet, "/api/v1/portal/search?q="+k.word, nil)
	text := text2892(out)
	if (status != http.StatusOK && status != http.StatusForbidden) || strings.Contains(strings.ToLower(text), strings.ToLower(k.word)) {
		t.Errorf("an external persona: %d %s", status, text)
	}
	for _, source := range []string{"projects", "sites", "applications", "collections"} {
		if strings.Contains(text, `"`+source+`"`) {
			t.Errorf("an external persona is told of %s: %s", source, text)
		}
	}
}

// TestIssue3588_ANewNameIsFoundOnTheNextSearch: and the old one is not.
func TestIssue3588_ANewNameIsFoundOnTheNextSearch(t *testing.T) {
	k := newThings3588(t)
	next := word3588()
	k.owner.call("manage_project", map[string]any{"command": "update", "project": k.project, "name": next + " Road"})
	if status, out := k.owner.rest(http.MethodPut, "/api/v1/portal/collections/"+k.collection, jsonBody(t, map[string]any{"name": next + " Plans"})); !succeeded(status) {
		t.Fatalf("renaming the collection: %d %v", status, out)
	}
	for where, hits := range k.both(t, k.owner, next) {
		if !slices.Contains(hits, "projects "+k.project) || !slices.Contains(hits, "collections "+k.collection) {
			t.Errorf("%s: the new name finds %v", where, hits)
		}
	}
	for where, hits := range k.both(t, k.owner, k.word) {
		if slices.Contains(hits, "projects "+k.project) || slices.Contains(hits, "collections "+k.collection) {
			t.Errorf("%s: the old name still finds %v", where, hits)
		}
	}
}

// TestIssue3588_NamesAreFoundWhileNothingIsEmbedded: with an embedding server
// that says nothing.
func TestIssue3588_NamesAreFoundWhileNothingIsEmbedded(t *testing.T) {
	p := newPlatform3698(t)
	p.delay.Store(silent3698)
	p.exec(t,
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('s1', 'quayside-shop', 'admin3698@example.com', 'admin3698@example.com')`,
		`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('p1', 'quayside-orders', 'admin3698@example.com', 'admin3698@example.com')`,
		`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c1', 'ADMIN', 'admin3698@example.com', 'Quayside plans')`,
		`INSERT INTO projects (id, name, created_by) VALUES ('prj_1', 'Quayside Street', 'admin3698@example.com')`,
		`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('prj_1', 'admin3698@example.com', 'lead', 'admin3698@example.com')`,
	)
	for _, words := range []string{"quayside", "quay"} {
		for where, hits := range (&things3588{}).both(t, p.admin, words) {
			for _, want := range []string{"projects prj_1", "sites quayside-shop", "applications quayside-orders", "collections c1"} {
				if !slices.Contains(hits, want) {
					t.Errorf("%s: %q does not find %s: %s", where, words, want, fmt.Sprint(hits))
				}
			}
		}
	}
}
