//go:build integration

package acceptance

import (
	"database/sql"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3711: attributes on epics and work items, and a type for a
// length of time. An administrator puts a group on every epic or every work
// item, or a Lead turns one on for the work of a project under Details; people
// fill the values in on the item's page and in the new item and new epic forms,
// which send what these criteria send; an agent through manage_project. The
// Work tab, its archive and the list of work across projects filter by them.
//
// Wire forms: manage_project's attributes is sent as an object and as a string
// of JSON, on epic_create, epic_update, work_create, work_update and in each
// entry of work_items, which is itself sent as an array and as a string of
// JSON; as the filter of work_list and epics it is an object and a string of
// JSON, a test in it a plain value or an object of op and value. The portal's
// routes take JSON objects (POST and PATCH work, POST and PATCH epics, PATCH
// item-attributes, PUT attribute-groups with kind a string and on a boolean),
// and attr parameters in the query; the admin attribute routes take their JSON
// objects.

// kinds3711 is where a group of these criteria goes, and on which of those it
// is on every one.
type kinds3711 struct {
	kinds     []string
	epic, all bool
}

// group3711 defines a group with its attributes, on every epic or work item
// where asked for until the criterion ends, and answers its key.
func group3711(t *testing.T, admin *client, label string, on kinds3711, attributes ...map[string]any) string {
	t.Helper()
	label += " " + unique1579()
	key := defineGroup3156(t, admin, label, on.kinds, attributes...)
	if !on.epic && !on.all {
		return key
	}
	put := func(epic, all bool) (int, map[string]any) {
		return admin.rest(http.MethodPut, "/api/v1/admin/attribute-groups/"+key, jsonBody(t, map[string]any{
			"label": label, "description": "Acceptance #3711", "visibility": "readers", "kinds": on.kinds, "new": true,
			"on_every_epic": epic, "on_every_work_item": all,
		}))
	}
	if status, got := put(on.epic, on.all); status != http.StatusOK || got["on_every_work_item"] != on.all || got["on_every_epic"] != on.epic {
		t.Fatalf("putting the group on every one: %d %v", status, got)
	}
	// Every other criterion's items are of the same platform.
	t.Cleanup(func() {
		if status, got := put(false, false); status != http.StatusOK {
			t.Errorf("taking the group off: %d %v", status, got)
		}
	})
	return key
}

var priority3711 = map[string]any{"label": "Priority", "type": "choice", "show_in_lists": true, "options": []any{
	map[string]any{"label": "High", "aliases": []any{}}, map[string]any{"label": "Low", "aliases": []any{}},
}}

// newWork3711 is a project of the Lead's that the peer is a Member of.
func newWork3711(t *testing.T, name string) *work3259 {
	t.Helper()
	w := newWork3259(t, name)
	w.member(t, emailPeer2892, "member")
	return w
}

// ask3711 is a portal request of c's, which has to be answered with want.
func ask3711(t *testing.T, c *client, want int, method, path string, body map[string]any) map[string]any {
	t.Helper()
	var sent io.Reader = http.NoBody
	if body != nil {
		sent = jsonBody(t, body)
	}
	status, got := c.rest(method, "/api/v1/portal"+path, sent)
	if status != want {
		t.Fatalf("%s %s answered %d, want %d: %v", method, path, status, want, got)
	}
	return got
}

// values3711 is the item as c's portal and c's agent read it, which have to agree on
// the values of a group.
func (w *work3259) values3711(t *testing.T, c *client, ref, group string) map[string][]string {
	t.Helper()
	page := asMap(ask3711(t, c, http.StatusOK, http.MethodGet, "/projects/"+w.id+"/work/"+ref, nil)["work_item"])
	seen, told := values3156(groupOf3156(page, group)), values3156(groupOf3156(w.get(t, c, ref), group))
	if !maps.EqualFunc(seen, told, slices.Equal) {
		t.Errorf("%s: the portal shows %v and manage_project answers %v", ref, seen, told)
	}
	return seen
}

// TestIssue3711_AGroupOnEveryWorkItemReadsTheSameEverywhere covers criterion 1:
// a Member fills in a group that is on every work item, through the portal and
// through manage_project in each form it takes, and an epic's the same way.
func TestIssue3711_AGroupOnEveryWorkItemReadsTheSameEverywhere(t *testing.T) {
	w := newWork3711(t, "Tills")
	key := group3711(t, w.admin, "Planning", kinds3711{kinds: []string{"work_item", "epic"}, epic: true, all: true},
		priority3711, map[string]any{"label": "Supplier", "type": "text"})
	want := func(ref, priority, supplier string) {
		t.Helper()
		got := w.values3711(t, w.peer, ref, key)
		if !slices.Equal(got["priority"], []string{priority}) || !slices.Equal(got["supplier"], []string{supplier}) {
			t.Errorf("%s holds %v, want %s and %s", ref, got, priority, supplier)
		}
	}
	values := func(priority, supplier string) map[string]any {
		return map[string]any{key: map[string]any{"priority": priority, "supplier": supplier}}
	}
	ref := asString(ask3711(t, w.peer, http.StatusCreated, http.MethodPost, "/projects/"+w.id+"/work",
		map[string]any{"title": "Order the tills", "attributes": values("High", "Harbor")})["reference"])
	want(ref, "High", "Harbor")
	base := map[string]any{"project": w.id}
	call := func(command string, args map[string]any) map[string]any {
		t.Helper()
		send := map[string]any{"command": command}
		maps.Copy(send, base)
		maps.Copy(send, args)
		return w.peer.call("manage_project", send)
	}
	call("work_update", map[string]any{"ref": ref, "attributes": values("Low", "Pier")})
	want(ref, "Low", "Pier")
	call("work_update", map[string]any{"ref": ref, "attributes": asJSON(values("High", "Quay"))})
	want(ref, "High", "Quay")
	ask3711(t, w.peer, http.StatusOK, http.MethodPatch, "/projects/"+w.id+"/work/"+ref, map[string]any{"attributes": values("Low", "Wharf")})
	want(ref, "Low", "Wharf")

	one := asString(asMap(call("work_create", map[string]any{"title": "Train the staff", "attributes": values("Low", "Dock")})["work_item"])["reference"])
	want(one, "Low", "Dock")
	entries := []any{map[string]any{"title": "Fit the shelves", "attributes": values("High", "Slip")}, map[string]any{"title": "Test the scanner", "attributes": asJSON(values("Low", "Slip"))}}
	for form, items := range map[string]any{"an array": entries, "a string of JSON": asJSON(entries)} {
		for i, r := range rows3187(t, call("work_create", map[string]any{"work_items": items}), "results") {
			made := asMap(r["work_item"])
			if got := values3156(groupOf3156(made, key)); !slices.Equal(got["supplier"], []string{"Slip"}) || !slices.Equal(got["priority"], []string{[]string{"High", "Low"}[i]}) {
				t.Errorf("work_items as %s: entry %d holds %v: %v", form, i, got, r["error"])
			}
		}
	}

	// An epic, by the tool in both forms and by the portal.
	for form, sent := range map[string]any{"an object": values("High", "Basin"), "a string of JSON": asJSON(values("High", "Basin"))} {
		e := call("epic_create", map[string]any{"title": "Opening " + form, "attributes": sent})
		eref := asString(e["reference"])
		if got := values3156(groupOf3156(w.get(t, w.peer, eref), key)); !slices.Equal(got["supplier"], []string{"Basin"}) {
			t.Errorf("epic_create with %s: %v", form, got)
		}
		call("epic_update", map[string]any{"ref": eref, "attributes": map[string]any{key: map[string]any{"supplier": "Lock"}}})
		listed := rows3187(t, call("epics", nil), "epics")
		at := slices.IndexFunc(listed, func(x map[string]any) bool { return x["reference"] == eref })
		if at < 0 || !slices.Equal(values3156(groupOf3156(listed[at], key))["supplier"], []string{"Lock"}) {
			t.Errorf("epics after epic_update with %s: %v", form, listed)
		}
	}
	made := ask3711(t, w.peer, http.StatusCreated, http.MethodPost, "/projects/"+w.id+"/epics", map[string]any{"title": "Moving in", "attributes": values("Low", "Canal")})
	if got := values3156(groupOf3156(w.get(t, w.peer, asString(made["reference"])), key)); !slices.Equal(got["supplier"], []string{"Canal"}) {
		t.Errorf("an epic made in the portal holds %v", got)
	}
}

// TestIssue3711_ALeadTurnsAGroupOnForOneProject covers criterion 2, that a
// sub-project may choose for itself, and that a value turned off is kept.
func TestIssue3711_ALeadTurnsAGroupOnForOneProject(t *testing.T) {
	w, other := newWork3711(t, "Client"), newWork3711(t, "Warehouse")
	sub := &work3259{id: project2892(t, w.lead, "Client website", w.id), admin: w.admin, lead: w.lead, peer: w.peer, outside: w.outside}
	key := group3711(t, w.admin, "Billing", kinds3711{kinds: []string{"work_item", "epic"}}, map[string]any{"label": "Billing code", "type": "text"})
	refs := map[*work3259]string{}
	for _, p := range []*work3259{w, sub, other} {
		refs[p] = asString(p.item(t, map[string]any{"title": "Write the invoice"})["reference"])
	}
	has := func(p *work3259) bool { return groupOf3156(p.get(t, w.peer, refs[p]), key) != nil }
	turn := func(c *client, want int, p *work3259, on bool) {
		t.Helper()
		ask3711(t, c, want, http.MethodPut, "/projects/"+p.id+"/attribute-groups/"+key, map[string]any{"kind": "work_item", "on": on})
	}
	turn(w.peer, http.StatusForbidden, w, true)
	turn(w.outside, http.StatusNotFound, w, true)
	if has(w) || has(sub) || has(other) {
		t.Error("a group that is on for no project is on a work item")
	}
	turn(w.lead, http.StatusOK, w, true)
	if !has(w) || !has(sub) || has(other) {
		t.Errorf("turned on for one project: on its item %v, its sub-project's %v, another project's %v", has(w), has(sub), has(other))
	}
	epic := asString(w.do(t, "epic_create", map[string]any{"title": "Launch"})["reference"])
	if groupOf3156(w.get(t, w.lead, epic), key) != nil {
		t.Error("turned on for work items, it is on an epic")
	}
	set := map[string]any{"command": "work_update", "project": sub.id, "ref": refs[sub], "attributes": map[string]any{key: map[string]any{"billing-code": "NW-204"}}}
	w.peer.call("manage_project", set)
	turn(w.lead, http.StatusOK, sub, false)
	if !has(w) || has(sub) {
		t.Error("the sub-project's own choice is not kept to it")
	}
	refused2892(t, w.peer, set)
	turn(w.lead, http.StatusOK, sub, true)
	if got := sub.values3711(t, w.peer, refs[sub], key); !slices.Equal(got["billing-code"], []string{"NW-204"}) {
		t.Errorf("turned off and on again, the value is %v", got)
	}
}

// TestIssue3711_ADurationIsTypedInFourWays covers criterion 3, on the tool and
// in the portal.
func TestIssue3711_ADurationIsTypedInFourWays(t *testing.T) {
	w := newWork3711(t, "Estimates")
	key := group3711(t, w.admin, "Estimate", kinds3711{kinds: []string{"work_item"}, all: true}, map[string]any{"label": "Time estimate", "type": "duration"})
	ref := asString(w.item(t, map[string]any{"title": "Count the stock"})["reference"])
	of := func(typed any) map[string]any { return map[string]any{key: map[string]any{"time-estimate": typed}} }
	send := map[string]func(map[string]any){
		"manage_project": func(v map[string]any) {
			w.peer.call("manage_project", map[string]any{"command": "work_update", "project": w.id, "ref": ref, "attributes": v})
		},
		"the portal": func(v map[string]any) {
			ask3711(t, w.peer, http.StatusOK, http.MethodPatch, "/projects/"+w.id+"/work/"+ref, map[string]any{"attributes": v})
		},
	}
	for by, set := range send {
		for _, typed := range []string{"1h 30m", "1.5h", "90m", "1:30"} {
			set(of(nil))
			set(of(typed))
			if got := w.values3711(t, w.peer, ref, key); !slices.Equal(got["time-estimate"], []string{"1h 30m"}) {
				t.Errorf("%s typed through %s is shown as %v", typed, by, got)
			}
		}
	}
	both := []string{"2h for hours", "2m for minutes"}
	told := refused2892(t, w.peer, map[string]any{"command": "work_update", "project": w.id, "ref": ref, "attributes": of("2")})
	shown := asString(ask3711(t, w.peer, http.StatusBadRequest, http.MethodPatch, "/projects/"+w.id+"/work/"+ref, map[string]any{"attributes": of("2")})["detail"])
	for by, text := range map[string]string{"manage_project": told, "the portal": shown} {
		if !strings.Contains(text, both[0]) || !strings.Contains(text, both[1]) || !strings.Contains(text, "Time estimate") {
			t.Errorf("2 is refused by %s with %q", by, text)
		}
	}
	if got := w.values3711(t, w.peer, ref, key); !slices.Equal(got["time-estimate"], []string{"1h 30m"}) {
		t.Errorf("after the refusals it is %v", got)
	}
}

// TestIssue3711_EveryListOfWorkFiltersAlike covers criterion 4: the Work tab's
// list and board, the archive, the work of every project and manage_project
// keep the same items by an attribute of the item or of its epic.
func TestIssue3711_EveryListOfWorkFiltersAlike(t *testing.T) {
	w := newWork3711(t, "Relaunch")
	key := group3711(t, w.admin, "Planning", kinds3711{kinds: []string{"work_item"}, all: true}, priority3711, map[string]any{"label": "Time estimate", "type": "duration"})
	contract := group3711(t, w.admin, "Contract", kinds3711{kinds: []string{"epic"}, epic: true}, map[string]any{"label": "Phase", "type": "text"})
	phase := "Signed " + unique1579()
	epic := asString(w.do(t, "epic_create", map[string]any{"title": "Launch", "attributes": map[string]any{contract: map[string]any{"phase": phase}}})["reference"])
	in := func(priority, estimate string) map[string]any {
		v := map[string]any{"priority": priority}
		if estimate != "" {
			v["time-estimate"] = estimate
		}
		return map[string]any{key: v}
	}
	w.item(t, map[string]any{"title": "A", "state": "todo", "epic": epic, "attributes": in("High", "3h")})
	w.item(t, map[string]any{"title": "B", "state": "todo", "attributes": in("High", "30m")})
	w.item(t, map[string]any{"title": "C", "state": "todo", "attributes": in("Low", "")})
	old := asString(w.item(t, map[string]any{"title": "D", "state": "closed", "outcome": "done", "attributes": in("High", "")})["reference"])
	w.do(t, "work_archive", map[string]any{"ref": old})

	at := "/projects/" + w.id
	for _, f := range []struct {
		attr           string
		tool           map[string]any
		live, archived int
	}{
		{key + ".priority:is:High", map[string]any{key + ".priority": "High"}, 2, 1},
		{key + ".time-estimate:after:1h", map[string]any{key + ".time-estimate": map[string]any{"op": "after", "value": "1h"}}, 1, 0},
		{contract + ".phase:is:" + phase, map[string]any{contract + ".phase": phase}, 1, 0},
	} {
		q := "?attr=" + url.QueryEscape(f.attr)
		for name, count := range map[string]any{
			"the list":                  ask3711(t, w.peer, 200, http.MethodGet, at+"/work/list"+q, nil)["total"],
			"the board":                 float64(len(asList(ask3711(t, w.peer, 200, http.MethodGet, at+"/work"+q, nil)["items"]))),
			"the work of every project": ask3711(t, w.peer, 200, http.MethodGet, "/work/list"+q, nil)["total"],
			"work_list":                 float64(len(rows3187(t, w.do(t, "work_list", map[string]any{"attributes": f.tool}), "work_items"))),
			"work_list, a string":       float64(len(rows3187(t, w.do(t, "work_list", map[string]any{"attributes": asJSON(f.tool)}), "work_items"))),
		} {
			if count != float64(f.live) {
				t.Errorf("%s: %s has %v, want %d", f.attr, name, count, f.live)
			}
		}
		for name, count := range map[string]any{
			"the archive":            ask3711(t, w.peer, 200, http.MethodGet, at+"/work/list"+q+"&archived=true", nil)["total"],
			"work_list with archive": w.do(t, "work_list", map[string]any{"archived": true, "attributes": f.tool})["total"],
		} {
			if count != float64(f.archived) {
				t.Errorf("%s: %s has %v, want %d", f.attr, name, count, f.archived)
			}
		}
	}
	board := ask3711(t, w.peer, 200, http.MethodGet, at+"/work", nil)
	for _, it := range asList(board["items"]) {
		if text := text2892(asMap(it)["shown"]); !strings.Contains(text, "Priority") || strings.Contains(text, "Time estimate") {
			t.Errorf("a card shows %s, want the attribute that is shown in lists and no other", text)
		}
	}
	for form, sent := range map[string]any{"an object": map[string]any{contract + ".phase": phase}, "a string of JSON": asJSON(map[string]any{contract + ".phase": phase})} {
		if got := rows3187(t, w.do(t, "epics", map[string]any{"attributes": sent}), "epics"); len(got) != 1 || got[0]["reference"] != epic {
			t.Errorf("epics filtered with %s: %v", form, got)
		}
	}
}

// TestIssue3711_ALeadsOnlyAttributeReachesLeadsAlone covers criterion 5 and
// the threat model: a Member meets neither its value, its name nor a count, a
// filter by it is refused as one that does not exist, someone on no team gets
// nothing at all, and no log or audit row holds a value.
func TestIssue3711_ALeadsOnlyAttributeReachesLeadsAlone(t *testing.T) {
	w := newWork3711(t, "Refit")
	key := group3711(t, w.admin, "Money", kinds3711{kinds: []string{"work_item"}, all: true},
		map[string]any{"label": "Agreed margin", "type": "money", "visibility": "managers", "show_in_lists": true}, map[string]any{"label": "Supplier", "type": "text", "show_in_lists": true})
	margin, supplier := rate3156(), "kestrel-"+unique1579()
	values := map[string]any{key: map[string]any{"agreed-margin": margin + " USD", "supplier": supplier}}
	ref := asString(asMap(asMap(asList(w.do(t, "work_create", map[string]any{"work_items": []any{map[string]any{"title": "Order the tills", "state": "todo", "attributes": values}}})["results"])[0])["work_item"])["reference"])
	w.do(t, "work_update", map[string]any{"ref": ref, "attributes": map[string]any{key: map[string]any{"agreed-margin": nil}}})
	w.do(t, "work_update", map[string]any{"ref": ref, "attributes": asJSON(values)})
	page := asString(w.get(t, w.lead, ref)["id"])
	at := "/projects/" + w.id
	canary := map[string]string{"margin": margin}
	for _, path := range []string{
		at + "/work/" + ref, at + "/work", at + "/work/list", "/work/list", "/work/" + ref, at + "/timeline/lines", at + "/attribute-groups",
		"/item-attributes?kind=work_item&id=" + page, "/attribute-groups?kind=work_item",
	} {
		if text := text2892(ask3711(t, w.lead, 200, http.MethodGet, path, nil)); !strings.Contains(text, "Agreed margin") {
			t.Errorf("%s does not name the attribute to a Lead: %s", path, text)
		}
		text := text2892(ask3711(t, w.peer, 200, http.MethodGet, path, nil))
		noCanary(t, path, []byte(text), canary)
		if strings.Contains(text, "agreed-margin") || strings.Contains(text, "Agreed margin") {
			t.Errorf("%s names the attribute to a Member: %s", path, text)
		}
	}
	for _, command := range []string{"work_get", "work_list", "timeline"} {
		text := text2892(w.peer.call("manage_project", map[string]any{"command": command, "project": w.id, "ref": ref}))
		noCanary(t, command, []byte(text), canary)
		if strings.Contains(text, "agreed-margin") || strings.Contains(text, "Agreed margin") {
			t.Errorf("%s names the attribute to a Member: %s", command, text)
		}
	}

	// A filter by it, in every place one is taken.
	places := map[string]func(attribute string) string{
		"work_list": func(a string) string {
			return refused3156(t, w.peer, "manage_project", map[string]any{"command": "work_list", "project": w.id, "attributes": map[string]any{key + "." + a: map[string]any{"op": "set"}}})
		},
		"search": func(a string) string {
			return refused3156(t, w.peer, "search", map[string]any{"attributes": map[string]any{key + "." + a: map[string]any{"op": "set"}}, "purpose": purpose3156})
		},
	}
	for _, path := range []string{at + "/work", at + "/work/list", at + "/work-archive", "/work/list", "/attribute-work", "/attribute-work/list", "/search"} {
		places[path] = func(a string) string {
			return asString(ask3711(t, w.peer, http.StatusBadRequest, http.MethodGet, path+"?attr="+url.QueryEscape(key+"."+a+":set:"), nil)["detail"])
		}
	}
	for name, ask := range places {
		if hidden, missing := ask("agreed-margin"), ask("no-such"); hidden != strings.ReplaceAll(missing, "no-such", "agreed-margin") {
			t.Errorf("%s: refused a Leads-only attribute with %q and an unknown one with %q", name, hidden, missing)
		}
	}
	refused2892(t, w.peer, map[string]any{"command": "work_update", "project": w.id, "ref": ref, "attributes": map[string]any{key: map[string]any{"agreed-margin": "1.00 USD"}}})

	// Someone on no team, by the attribute that everyone may see.
	bySupplier := "?attr=" + url.QueryEscape(key+".supplier:is:"+supplier)
	if got := ask3711(t, w.lead, 200, http.MethodGet, "/work/list"+bySupplier, nil); got["total"] != float64(1) {
		t.Errorf("the Lead finds %v by the supplier", got["total"])
	}
	for _, path := range []string{"/work/list" + bySupplier, "/attribute-work/list" + bySupplier} {
		if text := text2892(ask3711(t, w.outside, 200, http.MethodGet, path, nil)); strings.Contains(text, ref) || strings.Contains(text, "Order the tills") {
			t.Errorf("%s gives someone on no team %s", path, text)
		}
	}
	for _, path := range []string{at + "/work/" + ref, at + "/work/list" + bySupplier, "/item-attributes?kind=work_item&id=" + page, at + "/attribute-groups"} {
		ask3711(t, w.outside, http.StatusNotFound, http.MethodGet, path, nil)
	}

	// A credential is refused, and nothing outside the values holds one of them.
	refusal := refused2892(t, w.lead, map[string]any{"command": "work_create", "project": w.id, "title": "Keep the key", "attributes": map[string]any{key: map[string]any{"supplier": credential2892}}})
	if !strings.Contains(refusal, "Supplier") || strings.Contains(refusal, "2892acceptance") {
		t.Errorf("a credential is refused with %q", refusal)
	}
	rows := text2892(refusedRows2892(t, w.admin, w.lead.sessionID))
	if !strings.Contains(rows, "agreed-margin") || strings.Contains(rows, "2892acceptance") {
		t.Errorf("the audit rows name no attribute, or hold the credential")
	}
	for value, name := range map[string]string{margin: "margin", supplier: "supplier"} {
		for table, row := range holding3156(t, value) {
			t.Errorf("the table %s holds the %s: %.300s", table, name, row)
		}
		noCanary(t, "the server log", []byte(platformLogs2709(t)), map[string]string{name: value})
	}
	// Last, since the searcher's own words are kept as what they searched for.
	if text := text2892(ask3711(t, w.outside, 200, http.MethodGet, "/search"+bySupplier, nil)); strings.Contains(text, ref) || strings.Contains(text, "Order the tills") {
		t.Errorf("search gives someone on no team %s", text)
	}
}

// TestIssue3711_AnUpgradeKeepsWhatThereWas covers criterion 6: a deployment on
// the schema of the last release, with a group on every project, one for
// knowledge pages that a page beneath a work item was given, and work with its
// built-in fields, starts on this build and has them as they were, and the
// group for knowledge pages is on no work item.
func TestIssue3711_AnUpgradeKeepsWhatThereWas(t *testing.T) {
	second := startSecond2412(t)
	admin := second.admin
	call := func(args map[string]any) map[string]any { return admin.call("manage_project", args) }
	define := func(label string, in map[string]any, attribute string) string {
		t.Helper()
		body := map[string]any{"label": label, "description": "", "visibility": "readers"}
		maps.Copy(body, in)
		_, saved := admin.rest(http.MethodPost, "/api/v1/admin/attribute-groups", jsonBody(t, body))
		key := asString(saved["key"])
		if status, got := admin.rest(http.MethodPost, "/api/v1/admin/attribute-groups/"+key+"/attributes", jsonBody(t, map[string]any{"label": attribute, "type": "text"})); status != http.StatusOK && status != http.StatusCreated {
			t.Fatalf("defining %s: %d %v, %v", label, status, got, saved)
		}
		return key
	}
	client := define("Client", map[string]any{"kinds": []string{"project"}, "on_every_project": true}, "Code")
	filing := define("Filing", map[string]any{"kinds": []string{"knowledge_page"}}, "Shelf")
	project := asString(call(map[string]any{"command": "create", "name": "Harbor"})["id"])
	call(map[string]any{"command": "update", "project": project, "attributes": map[string]any{client: map[string]any{"code": "NW-204"}}})
	call(map[string]any{"command": "set_member", "project": project, "email": emailPeer2892, "role": "member"})
	it := asMap(call(map[string]any{"command": "work_create", "project": project, "title": "Paint the quay", "state": "blocked", "blocked_reason": "Rain", "assignee": emailPeer2892, "due": "2027-03-01"})["work_item"])
	ref, page := asString(it["reference"]), asString(it["id"])

	second.stop()
	const lastRelease = 425 // the last migration of v1.200.2
	downTo3156(t, second.platformDB(), lastRelease)
	// The last release took a group for knowledge pages on the page beneath a
	// work item, through the page's own route.
	platformPSQL3156(t, second.platformDB(), fmt.Sprintf(`
		INSERT INTO item_attribute_groups (item_kind, item_id, group_id) SELECT 'knowledge_page', '%[1]s', id FROM attribute_groups WHERE key = '%[2]s';
		INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, match_text)
			SELECT 'atv_before', 'knowledge_page', '%[1]s', a.id, 0, 'S-9', 's-9' FROM attributes a JOIN attribute_groups g ON g.id = a.group_id WHERE g.key = '%[2]s';`, page, filing))
	before := stored3711(t, second.platformDB())
	bin, err := issue2121Bin()
	if err != nil {
		t.Fatal(err)
	}
	second.startWith(t, bin, second.config3156(t))
	if after := stored3711(t, second.platformDB()); !slices.Equal(before, after) {
		t.Errorf("groups and values as stored before the upgrade:\n%s\nafter:\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
	}

	admin = connectAtFor(t, second.base, devAPIKey(), 5*time.Minute)
	if got := values3156(groupOf3156(call(map[string]any{"command": "get", "project": project}), client)); !slices.Equal(got["code"], []string{"NW-204"}) {
		t.Errorf("the project holds %v", got)
	}
	now := asMap(call(map[string]any{"command": "work_get", "ref": ref})["work_item"])
	for _, k := range []string{"title", "state", "blocked_reason", "assignee", "due", "epic", "version"} {
		if fmt.Sprint(now[k]) != fmt.Sprint(it[k]) {
			t.Errorf("the work item's %s is %v, and was %v", k, now[k], it[k])
		}
	}
	for _, kind := range []string{"knowledge_page", "work_item"} {
		_, got := admin.rest(http.MethodGet, "/api/v1/portal/item-attributes?kind="+kind+"&id="+page, http.NoBody)
		if text := text2892(got); strings.Contains(text, "S-9") || strings.Contains(text, "Shelf") {
			t.Errorf("the group for knowledge pages is on the work item, read as a %s: %s", kind, text)
		}
	}
	if got := asList(now["attributes"]); len(got) != 0 {
		t.Errorf("the work item has the groups %v", got)
	}
	_, catalog := admin.rest(http.MethodGet, "/api/v1/admin/attribute-groups", http.NoBody)
	for _, g := range asList(catalog["groups"]) {
		group := asMap(g)
		if group["on_every_epic"] == true || group["on_every_work_item"] == true || (group["key"] == client) != (group["on_every_project"] == true) {
			t.Errorf("a group is somewhere it was not: %v", group)
		}
	}
	call(map[string]any{"command": "work_update", "ref": ref, "state": "closed", "outcome": "done"})
	if got := asMap(call(map[string]any{"command": "work_get", "ref": ref})["work_item"]); got["state"] != "closed" || got["outcome"] != "done" {
		t.Errorf("its built-in fields are not written: %v", got)
	}
}

// stored3711 is every group and value of a deployment as it is stored.
func stored3711(t *testing.T, db string) []string {
	t.Helper()
	conn, err := sql.Open("postgres", strings.Replace(issue1694DevDSN(), "/mcp_platform?", "/"+db+"?", 1))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // test
	rows, err := conn.QueryContext(t.Context(), `
		SELECT concat_ws(' ', 'group', key, label, kinds::text, every_project, builtin) FROM attribute_groups
		UNION ALL SELECT concat_ws(' ', 'on', item_kind, item_id, group_id) FROM item_attribute_groups
		UNION ALL SELECT concat_ws(' ', 'value', id, item_kind, item_id, attribute_id, text_value, number_value) FROM item_attribute_values
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck // test
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
