//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Issue #3654: a person's stars and recently opened items are of every kind of
// the portal: projects, knowledge pages, prompts, automations, applications and
// sites beside assets, collections and views, and files among what they opened.
// Each is held to the rule of its own section at every read: an item the person
// can no longer open is in neither list, not by name and not in a number, and
// comes back with their access. One they cannot open is starred and recorded no
// more than one that does not exist, with the same answer. Deleting an item
// ends both. manage_asset lists what it listed before.
//
// Wire forms: POST /api/v1/portal/recents takes a JSON object {kind, id} of
// strings; PUT and DELETE /api/v1/portal/favorites/{kind}/{id} take both in the
// path; the two lists take kind absent, once and repeated, sort as added or name
// (favorites only) and limit as a number, all in the query. An application and a
// site are named by their name, everything else by its id.

const (
	recents3654   = "/api/v1/portal/recents"
	favorites3654 = "/api/v1/portal/favorites"
)

// item3654 is one item the owner made and the peer opens.
type item3654 struct {
	kind, id, name string
	// end takes the peer's access, and back gives it again; none where the whole
	// section is open to whoever has it.
	end, back func()
	// gone deletes the item.
	gone func()
}

func (it item3654) body() map[string]any { return map[string]any{"kind": it.kind, "id": it.id} }

// list3654 is one of the lists as c reads it: "kind id" in its order, and the answer as it is.
func list3654(t *testing.T, c *client, path string) (got []string, raw string) {
	t.Helper()
	out := c.got(path)
	got = []string{}
	for _, it := range rows(t, out, "items") {
		got = append(got, asString(it["kind"])+" "+asString(it["id"]))
	}
	return got, asJSON(out)
}

// starred3654 is the ids of every item of a kind c starred.
func starred3654(t *testing.T, c *client, kind string) (ids []string) {
	t.Helper()
	all, _ := c.got(favorites3654 + "/ids?kind=" + kind)["ids"].([]any)
	for _, id := range all {
		ids = append(ids, asString(id))
	}
	return ids
}

// kinds3654 makes one item of each kind.
func kinds3654(t *testing.T, w *work3259) []item3654 {
	t.Helper()
	member := func() { w.do(t, "set_member", map[string]any{"email": emailPeer2892, "role": "member"}) }
	left := func() { w.do(t, "remove_member", map[string]any{"email": emailPeer2892}) }
	member()
	word := nonce("acc3654")
	page := page3323(t, w, "Lease "+word, "What was signed.", "")
	status, raw := upload2892(t, w.lead, w.id)
	var file map[string]any
	if json.Unmarshal([]byte(raw), &file) != nil || !succeeded(status) {
		t.Fatalf("uploading: %d %s", status, raw)
	}
	// One prompt is shared with the peer, whom the end of the share leaves without it.
	prompt := asString(w.lead.promptMade(word, "Read the lease.", nil)["id"])
	share := func() string {
		status, out := w.lead.rest(http.MethodPost, promptsAPI+"/"+prompt+"/shares", jsonBody(t, map[string]any{"shared_with_email": emailPeer2892, "permission": "viewer"}))
		if !succeeded(status) {
			t.Fatalf("sharing the prompt: %d %v", status, out)
		}
		if s := asMap(out["share"]); s["id"] != nil {
			return asString(s["id"])
		}
		return asString(out["id"])
	}
	shared := share()
	automation, code := w.lead.automation("acc3654", regionReport, nil, nil)
	app := app2539(t, w.lead, w.admin, "kinds3654")
	site := site3378(t, "acc3654-", map[string]string{"index.html": "<h1>Stores</h1>"})
	open := func() {
		site.ok3378(t, site.key, http.MethodPost, "/access/share", map[string]any{"emails": []string{emailPeer2892}, "level": "view", "environments": []string{"dev"}})
	}
	open()
	return []item3654{
		{kind: "page", id: page, name: "Lease " + word, end: left, back: member, gone: func() { w.lead.does(http.StatusOK, http.MethodDelete, w.path("/pages/"+page), "", nil) }},
		{kind: "file", id: asString(file["id"]), name: "plan.txt", end: left, back: member, gone: func() { w.lead.rest(http.MethodDelete, "/api/v1/resources/"+asString(file["id"]), http.NoBody) }},
		{kind: "prompt", id: prompt, name: "Acceptance " + word, end: func() {
			if status, out := w.lead.rest(http.MethodDelete, "/api/v1/portal/shares/"+shared, http.NoBody); !succeeded(status) {
				t.Fatalf("ending the share of the prompt: %d %v", status, out)
			}
		}, back: func() { shared = share() }, gone: func() { w.admin.rest(http.MethodDelete, adminPromptsAPI+"/"+prompt, http.NoBody) }},
		{kind: "automation", id: automation, name: "Report " + code, gone: func() { w.lead.call("manage_script", map[string]any{"command": "delete", "name": code}) }},
		{kind: "application", id: app, name: app, gone: func() { w.admin.call("manage_application", map[string]any{"command": "delete", "application": app}) }},
		{kind: "site", id: site.name, name: site.name, end: func() {
			if status, out := site.rest(t, site.key, http.MethodDelete, "/access?email="+q(emailPeer2892), nil); !succeeded(status) {
				t.Fatalf("ending the access to the site: %d %v", status, out)
			}
		}, back: open, gone: func() { site.ok3378(t, keyAdmin2604, http.MethodDelete, "", nil) }},
		{kind: "project", id: w.id, end: left, back: member, gone: func() { w.do(t, "delete", nil) }},
	}
}

func TestIssue3654_EachKindIsOpenedStarredAndHeldToItsOwnRule(t *testing.T) {
	w := newWork3259(t, "Harbor "+nonce(""))
	for _, it := range kinds3654(t, w) {
		is, star := it.kind+" "+it.id, favorites3654+"/"+it.kind+"/"+it.id
		lists := []string{recents3654 + "?limit=200", favorites3654 + "?limit=200"}
		if status, out := w.peer.rest(http.MethodPost, recents3654, jsonBody(t, it.body())); status != http.StatusNoContent {
			t.Errorf("opening the %s: %d %v", it.kind, status, out)
			continue
		}
		if got, _ := list3654(t, w.peer, recents3654); len(got) == 0 || got[0] != is {
			t.Errorf("the %s opened last is not the first: %v", it.kind, got)
		}
		if it.kind == "file" {
			if status, out := w.peer.rest(http.MethodPut, star, http.NoBody); status != http.StatusBadRequest {
				t.Errorf("a file is starred: %d %v", status, out)
			}
			lists = lists[:1]
		} else {
			w.peer.does(http.StatusNoContent, http.MethodPut, star, "", nil)
			if got, _ := list3654(t, w.peer, favorites3654); len(got) == 0 || got[0] != is {
				t.Errorf("the %s starred last is not the first: %v", it.kind, got)
			}
			if ids := starred3654(t, w.peer, it.kind); !slices.Contains(ids, it.id) {
				t.Errorf("the star of the %s is not among those of its kind: %v", it.kind, ids)
			}
			if ids := starred3654(t, w.lead, it.kind); slices.Contains(ids, it.id) {
				t.Errorf("the owner is told that somebody starred the %s", it.kind)
			}
		}
		for who, c := range map[string]*client{"the owner": w.lead, "an administrator": w.admin} {
			for _, list := range lists {
				if got, _ := list3654(t, c, list); slices.Contains(got, is) {
					t.Errorf("%s is told that somebody opened or starred the %s", who, it.kind)
				}
			}
		}
		if it.end == nil {
			continue
		}
		it.end()
		for _, list := range lists {
			if got, raw := list3654(t, w.peer, list); slices.Contains(got, is) || it.name != "" && strings.Contains(raw, it.name) && it.kind != "file" {
				t.Errorf("without access to the %s it is still in %s: %.400s", it.kind, list, raw)
			}
		}
		if !slices.Contains([]string{"asset", "collection", "view", "file"}, it.kind) && slices.Contains(starred3654(t, w.peer, it.kind), it.id) {
			t.Errorf("without access to the %s it is still named among the stars of its kind", it.kind)
		}
		nothing := map[string]any{"kind": it.kind, "id": "acc3654-nothing"}
		if a, b := answer3654(t, w.peer, http.MethodPost, recents3654, it.body()), answer3654(t, w.peer, http.MethodPost, recents3654, nothing); a != b || !strings.HasPrefix(a, "404 ") {
			t.Errorf("recording a %s they cannot open answers %s, and one that is not there %s", it.kind, a, b)
		}
		if it.kind != "file" {
			if a, b := answer3654(t, w.peer, http.MethodPut, star, nil), answer3654(t, w.peer, http.MethodPut, favorites3654+"/"+it.kind+"/acc3654-nothing", nil); a != b || !strings.HasPrefix(a, "404 ") {
				t.Errorf("starring a %s they cannot open answers %s, and one that is not there %s", it.kind, a, b)
			}
		}
		it.back()
		for _, list := range lists {
			if got, _ := list3654(t, w.peer, list); !slices.Contains(got, is) {
				t.Errorf("with the access to the %s again it is not in %s", it.kind, list)
			}
		}
	}
}

// answer3654 is the status and the words of an answer.
func answer3654(t *testing.T, c *client, method, path string, body any) string {
	t.Helper()
	status, out := c.rest(method, path, jsonBody(t, body))
	return fmt.Sprint(status, " ", out["title"], " ", out["detail"])
}

// TestIssue3654_ADeletedItemIsInNeitherList: also where a new item of the same
// name takes its place, as an application's can.
func TestIssue3654_ADeletedItemIsInNeitherList(t *testing.T) {
	w := newWork3259(t, "Gone "+nonce(""))
	items := kinds3654(t, w)
	for _, it := range items {
		if status, out := w.lead.rest(http.MethodPost, recents3654, jsonBody(t, it.body())); status != http.StatusNoContent {
			t.Fatalf("opening the %s: %d %v", it.kind, status, out)
		}
		if it.kind != "file" {
			w.lead.does(http.StatusNoContent, http.MethodPut, favorites3654+"/"+it.kind+"/"+it.id, "", nil)
		}
	}
	for _, it := range items {
		it.gone()
		for _, list := range []string{recents3654 + "?limit=200", favorites3654 + "?limit=200"} {
			if got, _ := list3654(t, w.lead, list); slices.Contains(got, it.kind+" "+it.id) {
				t.Errorf("the deleted %s is in %s", it.kind, list)
			}
		}
		if it.kind == "application" {
			w.lead.call("manage_application", map[string]any{"command": "create", "name": it.id, "description": "Acceptance #3654"})
			if got, _ := list3654(t, w.lead, favorites3654+"?limit=200"); slices.Contains(got, "application "+it.id) {
				t.Error("a new application is starred because of the one that had its name")
			}
		}
	}
}

// TestIssue3654_APersonFromOutsideHasWhatTheirPersonaAdmits: files and assets
// shared with them, and nothing of the sections they do not have.
func TestIssue3654_APersonFromOutsideHasWhatTheirPersonaAdmits(t *testing.T) {
	admin := connect(t)
	person := newPerson2290(t, admin, newPersona2290(t, admin, "out-3654", map[string]any{"external": true}), "out3654")
	shared := newWorld3661(t, admin)
	for _, kind := range []string{"asset", "collection", "file"} {
		shared.share(t, admin, kind, map[string]any{"shared_with_email": person.email, "permission": "viewer"})
		if status, out := person.do(t, http.MethodPost, recents3654, map[string]any{"kind": kind, "id": shared.ids[kind]}); status != http.StatusNoContent {
			t.Errorf("opening the %s shared with them: %d %v", kind, status, out)
		}
	}
	w := newWork3259(t, "Inside "+nonce(""))
	for _, it := range kinds3654(t, w) {
		if status, out := person.do(t, http.MethodPost, recents3654, it.body()); status != http.StatusNotFound {
			t.Errorf("someone from outside records a %s: %d %v", it.kind, status, out)
		}
	}
	status, out := person.do(t, http.MethodGet, recents3654, nil)
	got := []string{}
	for _, it := range asList(out["items"]) {
		got = append(got, asString(it["kind"]))
	}
	if status != http.StatusOK || !slices.Equal(got, []string{"file", "collection", "asset"}) {
		t.Errorf("they opened %d %v; want the file, the collection and the asset", status, got)
	}
}

// TestIssue3654_TheAgentsListsAreAsBefore: manage_asset lists assets,
// collections and views, whatever else was opened.
func TestIssue3654_TheAgentsListsAreAsBefore(t *testing.T) {
	w := newWork3259(t, "Agent "+nonce(""))
	id := saveAsset2502(t, w.lead, nonce("acc3654 "), "text/html", "<p>one</p>", nil)
	for _, body := range []map[string]any{{"kind": "asset", "id": id}, {"kind": "project", "id": w.id}} {
		if status, out := w.lead.rest(http.MethodPost, recents3654, jsonBody(t, body)); status != http.StatusNoContent {
			t.Fatalf("opening %v: %d %v", body, status, out)
		}
		w.lead.does(http.StatusNoContent, http.MethodPut, favorites3654+"/"+asString(body["kind"])+"/"+asString(body["id"]), "", nil)
	}
	for _, action := range []string{"list_recents", "list_favorites"} {
		items := rows(t, w.lead.call("manage_asset", map[string]any{"action": action, "limit": 50}), "items")
		if len(items) == 0 || items[0]["id"] != id {
			t.Errorf("%s does not begin with the asset: %.300s", action, asJSON(items))
		}
		for _, it := range items {
			if kind := asString(it["kind"]); !slices.Contains([]string{"asset", "collection", "view"}, kind) {
				t.Errorf("%s has a %s", action, kind)
			}
		}
	}
}

// TestIssue3654_BothListsAnswerAtOnce: with everything this person opened in
// the run, the quickest of a few reads is under 200 ms (with 5,000 opens it is
// measured on the database, TestTheLibraryIsFastRealDB).
func TestIssue3654_BothListsAnswerAtOnce(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	for _, path := range []string{recents3654 + "?limit=8", favorites3654 + "?limit=8"} {
		best := time.Hour
		for range 5 {
			began := time.Now()
			c.got(path)
			best = min(best, time.Since(began))
		}
		if best > 200*time.Millisecond {
			t.Errorf("%s takes %s at best", path, best)
		}
	}
}
