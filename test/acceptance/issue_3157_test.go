//go:build integration

package acceptance

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3157: attributes on every kind of item. A group that applies
// to a kind is added to an item of it and filled in by whoever manages the
// item, in the portal and through the kind's own tool; each kind's list is
// filtered by a value the item holds or a project's; the All work page and
// search say which. A managers-only value, an item the caller cannot open and
// a public link show nobody anything.
//
// Wire forms: attributes is sent as an object and as a string of JSON on the
// update of manage_site, manage_application, manage_script, manage_asset (an
// asset, several assets and a collection), manage_resource (a file and a
// folder) and manage_prompt, with a value as a string, as an array and as an
// object of value and label; as a filter on each one's list in both forms;
// add_group and remove_group are strings and clear_values a boolean. PATCH
// /api/v1/portal/item-attributes and POST /api/v1/portal/attribute-values take
// JSON objects; attribute-matches and attribute-work take attr parameters in
// the query.

// kinds3157 is the kinds whose own tool reads and sets attributes.
var kinds3157 = []string{"site", "application", "automation", "asset", "collection", "resource", "resource_folder", "prompt"}

// item3157 is one item and how its kind's tool names it.
type item3157 struct {
	// id is the item as a project link and the portal's routes name it.
	kind, id, tool       string
	get, update, listing map[string]any
	// shows is what a list answer carries for it; "" is a kind with no list.
	shows string
}

// group3157 is a group on every one of these kinds, and another on projects
// only.
type group3157 struct {
	group3156
	projectsOnly string
}

func newGroup3157(t *testing.T) group3157 {
	t.Helper()
	g := group3157{group3156: group3156{
		admin: connectAs(t, keyAdmin2604), lead: connectAs(t, keyOwner2892),
		member: connectAs(t, keyPeer2892), outsider: connectAs(t, keyOutsider2892), stamp: unique1579(),
	}}
	code := map[string]any{"label": "Billing code", "type": "text", "show_in_lists": true}
	g.key = defineGroup3156(t, g.admin, "Deliverable "+g.stamp, append([]string{"project"}, kinds3157...), code,
		map[string]any{"label": "Contacts", "type": "email", "multiple": true},
		map[string]any{"label": "Rate", "type": "money", "visibility": "managers", "show_in_lists": true})
	g.projectsOnly = defineGroup3156(t, g.admin, "Engagement "+g.stamp, []string{"project"}, map[string]any{"label": "Client", "type": "text"})
	return g
}

// items3157 is one new item of every kind, as c files them.
func items3157(t *testing.T, c *client, label string) []item3157 {
	t.Helper()
	out := []item3157{}
	for _, f := range fixtures2990(t, c, "3157"+label) {
		l := lists2990[f.kind]
		it := item3157{kind: f.kind, id: f.link, tool: l.tool, shows: f.shows, listing: l.args}
		switch f.kind {
		case "asset":
			it.get, it.update = map[string]any{"action": "get", "asset_id": f.link}, map[string]any{"action": "update", "asset_id": f.link}
		case "collection":
			it.get, it.update = map[string]any{"action": "get_collection", "collection_id": f.link}, map[string]any{"action": "update_collection", "collection_id": f.link}
		case "automation":
			it.get, it.update = map[string]any{"command": "get", "name": f.shows}, map[string]any{"command": "update", "name": f.shows}
		case "application", "site":
			it.get, it.update = map[string]any{"command": "get", f.kind: f.link}, map[string]any{"command": "update", f.kind: f.link}
		case "prompt":
			name := promptName3157(t, c, f.link)
			it.get, it.update = map[string]any{"command": "get", "name": name}, map[string]any{"command": "update", "name": name}
		}
		out = append(out, it)
	}
	return append(out, files3157(t, c, label)...)
}

// promptName3157 is the name manage_prompt takes for the prompt id.
func promptName3157(t *testing.T, c *client, id string) string {
	t.Helper()
	list, _ := listOf2990(t, c, "prompt", nil)["prompts"].([]any)
	for _, raw := range list {
		if p, _ := raw.(map[string]any); p["id"] == id {
			return asString(p["name"])
		}
	}
	t.Fatalf("the list does not carry the prompt %s", id)
	return ""
}

// files3157 is a file in a folder of the global library, and that folder.
func files3157(t *testing.T, c *client, label string) []item3157 {
	t.Helper()
	folder := "acc-3157/" + label + "-" + strings.ToLower(unique1579())
	out := c.call("manage_resource", map[string]any{
		"action": "create", "scope": "global", "path": folder, "filename": "brief.csv", "content_type": "text/csv",
		"display_name": "Acceptance 3157", "description": "Acceptance #3157.", "content": "day,high\nmon,71\n",
	})
	id := asString(out["resource_id"])
	if id == "" {
		t.Fatalf("filing the file: %v", out)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	ref := "mcp:resource:" + id
	return []item3157{
		{
			kind: "resource", id: id, tool: "manage_resource", shows: id,
			get: map[string]any{"action": "get", "reference": ref}, update: map[string]any{"action": "update", "reference": ref},
			listing: map[string]any{"action": "list", "limit": 200},
		},
		{
			kind: "resource_folder", id: "global/" + folder, tool: "manage_resource",
			get:    map[string]any{"action": "list", "scope": "global", "path": folder},
			update: map[string]any{"action": "update", "scope": "global", "path": folder},
		},
	}
}

// with is args and more.
func with3157(args, more map[string]any) map[string]any {
	out := maps.Clone(args)
	maps.Copy(out, more)
	return out
}

// held is the group's values as the item's tool answers c, nil when the item
// does not show the group.
func (g group3157) held(c *client, it item3157) map[string][]string {
	got := c.call(it.tool, maps.Clone(it.get))
	if file, nested := got["resource"].(map[string]any); nested {
		got = file
	}
	group := groupOf3156(got, g.key)
	if group == nil {
		return nil
	}
	return values3156(group)
}

// set updates the item through its tool as c.
func (it item3157) set(c *client, more map[string]any) map[string]any {
	return c.call(it.tool, with3157(it.update, more))
}

// portal is a portal route about the item.
func (it item3157) portal() string {
	return "/api/v1/portal/item-attributes?kind=" + it.kind + "&id=" + url.QueryEscape(it.id)
}

// code is the group's billing code as attributes set it.
func (g group3157) code(value any) map[string]any {
	return map[string]any{g.key: map[string]any{"billing-code": value}}
}

// TestIssue3157_EveryKindHoldsAttributesThroughItsToolAndThePortal covers
// criteria 1, 4 and 8: on every kind a group is added and filled in by the
// kind's own tool, in each JSON form, and in the portal; a change of nothing
// but attributes is one; and a group of another kind is refused with nothing
// changed.
func TestIssue3157_EveryKindHoldsAttributesThroughItsToolAndThePortal(t *testing.T) {
	g := newGroup3157(t)
	for _, it := range items3157(t, g.admin, "set") {
		t.Run(it.kind, func(t *testing.T) {
			if got := g.held(g.admin, it); got != nil {
				t.Fatalf("a new item shows the group: %v", got)
			}
			it.set(g.admin, map[string]any{"add_group": g.key, "attributes": map[string]any{g.key: map[string]any{
				"billing-code": "ACME-1", "contacts": []any{"dana@example.com", map[string]any{"value": "ap@example.com", "label": "Accounts"}},
			}}})
			got := g.held(g.admin, it)
			if !slices.Equal(got["billing-code"], []string{"ACME-1"}) || !slices.Equal(got["contacts"], []string{"dana@example.com", "Accounts ap@example.com"}) {
				t.Errorf("after an object: %v", got)
			}
			it.set(g.admin, map[string]any{"attributes": fmt.Sprintf(`{%q: {"billing-code": "ACME-2"}}`, g.key)})
			if got := g.held(g.admin, it); !slices.Equal(got["billing-code"], []string{"ACME-2"}) || len(got["contacts"]) != 2 {
				t.Errorf("after a string of JSON: %v", got)
			}

			status, card := g.admin.rest(http.MethodPatch, it.portal(), jsonBody(t, map[string]any{"attributes": g.code("ACME-3")}))
			if status != http.StatusOK || !strings.Contains(text2892(card), "ACME-3") {
				t.Errorf("setting it in the portal: %d %v", status, card)
			}
			if got := g.held(g.admin, it); !slices.Equal(got["billing-code"], []string{"ACME-3"}) {
				t.Errorf("the tool reads %v after the portal's change", got["billing-code"])
			}

			text := refused3156(t, g.admin, it.tool, with3157(it.update, map[string]any{
				"description": "Never saved 3157", "add_group": g.projectsOnly, "attributes": g.code("ACME-4"),
			}))
			if !strings.Contains(text, "applies to projects") {
				t.Errorf("a group of another kind: %s", text)
			}
			status, refusal := g.admin.rest(http.MethodPatch, it.portal(), jsonBody(t, map[string]any{"add_group": g.projectsOnly}))
			if status != http.StatusBadRequest || !strings.Contains(text2892(refusal), "applies to projects") {
				t.Errorf("a group of another kind in the portal: %d %v", status, refusal)
			}
			if text := text2892(g.admin.call(it.tool, maps.Clone(it.get))); strings.Contains(text, "Never saved 3157") || strings.Contains(text, "ACME-4") {
				t.Errorf("a refused update changed the item: %s", text)
			}

			it.set(g.admin, map[string]any{"remove_group": g.key})
			it.set(g.admin, map[string]any{"add_group": g.key})
			if got := g.held(g.admin, it); !slices.Equal(got["billing-code"], []string{"ACME-3"}) {
				t.Errorf("adding a removed group back shows %v", got)
			}
			it.set(g.admin, map[string]any{"remove_group": g.key, "clear_values": true})
			it.set(g.admin, map[string]any{"add_group": g.key})
			if got := g.held(g.admin, it); len(got["billing-code"]) != 0 {
				t.Errorf("cleared values came back: %v", got)
			}
		})
	}
}

// TestIssue3157_SeveralAssetsTakeAttributesInOneCall covers criterion 1 on
// manage_asset's asset_ids: each is its own change, reported on its own.
func TestIssue3157_SeveralAssetsTakeAttributesInOneCall(t *testing.T) {
	g := newGroup3157(t)
	a, b := saveAsset1787(t, g.lead, "text/markdown", "# Logo "+g.stamp), saveAsset1787(t, g.lead, "text/markdown", "# Banner "+g.stamp)
	theirs := saveAsset1787(t, g.admin, "text/markdown", "# Not the owner's "+g.stamp)
	out := g.lead.call("manage_asset", map[string]any{"action": "update", "asset_ids": []any{a, b, theirs}, "add_group": g.key, "attributes": g.code("ACME-" + g.stamp)})
	if applied, _ := out["applied"].([]any); len(applied) != 2 {
		t.Errorf("updating two assets of their own and one that is not: %v", out)
	}
	for _, id := range []string{a, b} {
		if text := text2892(g.lead.call("manage_asset", map[string]any{"action": "get", "asset_id": id})); !strings.Contains(text, "ACME-"+g.stamp) {
			t.Errorf("the asset %s does not hold the code: %s", id, text)
		}
	}
	if text := text2892(g.admin.call("manage_asset", map[string]any{"action": "get", "asset_id": theirs})); strings.Contains(text, "ACME-"+g.stamp) {
		t.Errorf("someone else's asset was changed: %s", text)
	}
}

// TestIssue3157_AReaderOfASiteSeesTheReadersValuesOnly covers criterion 2 and
// the managers-only never: on the site page, in the list's column and filter
// and in manage_site, a reader is shown neither the rate nor that there is
// one, and cannot set anything.
func TestIssue3157_AReaderOfASiteSeesTheReadersValuesOnly(t *testing.T) {
	g := newGroup3157(t)
	rate := rate3156()
	canary := map[string]string{"rate": rate}
	site := "acc3157-" + strings.ToLower(g.stamp)
	g.lead.call("manage_site", map[string]any{"command": "create", "name": site, "description": "Acceptance #3157"})
	t.Cleanup(func() { _, _, _ = g.admin.callRaw("manage_site", map[string]any{"command": "delete", "site": site}) })
	update := func(more map[string]any) map[string]any {
		return with3157(map[string]any{"command": "update", "site": site}, more)
	}
	values := map[string]any{"billing-code": "ACME-" + g.stamp, "rate": rate + " USD"}
	g.lead.call("manage_site", update(map[string]any{"add_group": g.key, "attributes": map[string]any{g.key: values}}))
	it := item3157{kind: "site", id: site, tool: "manage_site", get: map[string]any{"command": "get", "site": site}}

	// An environment anyone signed in may visit shows its site to them and none
	// of its attributes.
	if text := g.member.callText2878("manage_site", maps.Clone(it.get)); strings.Contains(text, "ACME-") || strings.Contains(text, g.key) {
		t.Errorf("a site that is not shared answers %s", text)
	}
	if status, body := g.member.rest(http.MethodGet, it.portal(), nil); status != http.StatusNotFound {
		t.Errorf("the attributes of a site the caller cannot open: %d %v", status, body)
	}
	g.lead.call("manage_site", map[string]any{"command": "grant", "site": site, "email": emailPeer2892, "level": "view"})

	if got := g.held(g.lead, it); len(got["rate"]) != 1 {
		t.Errorf("the site's owner does not see the rate: %v", got)
	}
	seen := g.held(g.member, it)
	if _, there := seen["rate"]; there || !slices.Equal(seen["billing-code"], []string{"ACME-" + g.stamp}) {
		t.Errorf("a reader reads %v", seen)
	}
	answers := map[string]string{"manage_site get": g.member.callText2878("manage_site", maps.Clone(it.get))}
	for name, ask := range map[string]struct {
		method, path string
		body         map[string]any
	}{
		"the site page":     {method: http.MethodGet, path: it.portal()},
		"the list's column": {method: http.MethodPost, path: "/api/v1/portal/attribute-values", body: map[string]any{"kind": "site", "ids": []any{site}}},
		"the filter menu":   {method: http.MethodGet, path: "/api/v1/portal/attribute-groups?kind=site"},
	} {
		status, body := g.member.rest(ask.method, ask.path, jsonBody(t, ask.body))
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", name, status, body)
		}
		answers[name] = text2892(body)
	}
	for name, text := range answers {
		noCanary(t, name, []byte(text), canary)
		if strings.Contains(text, `"rate"`) || strings.Contains(text, `"Rate"`) {
			t.Errorf("%s names the Rate attribute to a reader", name)
		}
	}
	if !strings.Contains(answers["the list's column"], "ACME-"+g.stamp) {
		t.Errorf("the list's column does not show the reader the code: %s", answers["the list's column"])
	}

	list := func(attribute string, value any) map[string]any {
		return map[string]any{"command": "list", "attributes": map[string]any{g.at(attribute): value}}
	}
	byRate := refused3156(t, g.member, "manage_site", list("rate", rate+" USD"))
	unknown := refused3156(t, g.member, "manage_site", list("no-such", "1"))
	if byRate != strings.ReplaceAll(unknown, "no-such", "rate") {
		t.Errorf("a filter on the rate is refused with %q and on an unknown attribute with %q", byRate, unknown)
	}
	noCanary(t, "the filter's refusal", []byte(byRate), canary)
	if status, body := g.member.rest(http.MethodGet, "/api/v1/portal/attribute-matches?kind=site&attr="+url.QueryEscape(g.at("rate")+":set:"), nil); status != http.StatusBadRequest {
		t.Errorf("the Sites list filtered on the rate answers a reader %d %v", status, body)
	}
	if text := text2892(g.member.call("manage_site", list("billing-code", "ACME-"+g.stamp))); !strings.Contains(text, site) {
		t.Errorf("a reader's filter on the code does not find the site: %s", text)
	}
	if text := text2892(g.lead.call("manage_site", list("rate", rate+" USD"))); !strings.Contains(text, site) {
		t.Errorf("the owner's filter on the rate does not find the site: %s", text)
	}

	// A reader sets nothing, and a refused change names no value.
	refused3156(t, g.member, "manage_site", update(map[string]any{"attributes": g.code("TAKEN")}))
	if status, body := g.member.rest(http.MethodPatch, it.portal(), jsonBody(t, map[string]any{"attributes": g.code("TAKEN")})); status < 400 {
		t.Errorf("a reader set a value in the portal: %d %v", status, body)
	}
	text := refused3156(t, g.lead, "manage_site", update(map[string]any{"attributes": map[string]any{g.key: map[string]any{"rate": rate}}}))
	if !strings.Contains(text, "Rate") {
		t.Errorf("the refusal does not name the attribute: %s", text)
	}
	noCanary(t, "the refused change", []byte(text), canary)
	text = refused3156(t, g.lead, "manage_site", update(map[string]any{"attributes": g.code(credential2892)}))
	if !strings.Contains(text, "Billing code") || strings.Contains(text, "2892acceptance") {
		t.Errorf("a credential as a value: %s", text)
	}

	// The audit rows of these calls are written before the tables are searched.
	pollUntil(t, "the audit row of the owner's calls", 30*time.Second, func() (bool, string) {
		rows := text2892(g.admin.list("/api/v1/admin/audit/events?tool_name=manage_site&session_id=" + url.QueryEscape(g.lead.sessionID) + "&per_page=50"))
		return strings.Contains(rows, "billing-code"), rows
	})
	for table, row := range holding3156(t, rate) {
		t.Errorf("the table %s holds the rate: %.300s", table, row)
	}
	noCanary(t, "the server log", []byte(platformLogs2709(t)), canary)
}

// TestIssue3157_AnItemTheCallerCannotOpenIsNeverFound covers criterion 3: a
// value of an asset someone cannot open finds nothing for them, and is in no
// answer they are given.
func TestIssue3157_AnItemTheCallerCannotOpenIsNeverFound(t *testing.T) {
	g := newGroup3157(t)
	code := "HIDDEN-" + g.stamp
	asset := saveAsset1787(t, g.lead, "text/markdown", "# Private "+g.stamp)
	g.lead.call("manage_asset", map[string]any{"action": "update", "asset_id": asset, "add_group": g.key, "attributes": g.code(code)})

	filter := map[string]any{g.at("billing-code"): code}
	for name, text := range map[string]string{
		"the list":       g.outsider.callText2878("manage_asset", map[string]any{"action": "list", "attributes": filter}),
		"search":         g.outsider.callText2878("search", map[string]any{"attributes": filter, "purpose": purpose3156}),
		"contains, list": g.outsider.callText2878("manage_asset", map[string]any{"action": "list", "attributes": map[string]any{g.at("billing-code"): map[string]any{"op": "set"}}}),
	} {
		if strings.Contains(text, asset) {
			t.Errorf("%s finds an asset the caller cannot open: %s", name, text)
		}
	}
	absent := "asset-that-is-not-there"
	hidden := refused3156(t, g.outsider, "manage_asset", map[string]any{"action": "update", "asset_id": asset, "attributes": g.code("TAKEN")})
	missing := refused3156(t, g.outsider, "manage_asset", map[string]any{"action": "update", "asset_id": absent, "attributes": g.code("TAKEN")})
	for name, text := range map[string]string{"an asset that cannot be opened": hidden, "one that does not exist": missing} {
		if strings.Contains(text, code) || strings.Contains(text, "Billing") {
			t.Errorf("%s: %s", name, text)
		}
	}
	for _, path := range []string{"item-attributes?kind=asset&id=" + asset, "item-attributes?kind=asset&id=" + absent} {
		if status, body := g.outsider.rest(http.MethodGet, "/api/v1/portal/"+path, nil); status != http.StatusNotFound || strings.Contains(text2892(body), code) {
			t.Errorf("%s: %d %v", path, status, body)
		}
	}
	for path, ask := range map[string]map[string]any{
		"attribute-matches?kind=asset&attr=" + url.QueryEscape(g.at("billing-code")+":is:"+code): nil,
		"attribute-work?attr=" + url.QueryEscape(g.at("billing-code")+":is:"+code):               nil,
		"attribute-values": {"kind": "asset", "ids": []any{asset}},
	} {
		method, body := http.MethodGet, jsonBody(t, ask)
		if ask != nil {
			method = http.MethodPost
		}
		status, got := g.outsider.rest(method, "/api/v1/portal/"+path, body)
		if status != http.StatusOK || strings.Contains(text2892(got), asset) {
			t.Errorf("%s: %d %v", path, status, got)
		}
	}
	if text := g.lead.callText2878("manage_asset", map[string]any{"action": "list", "attributes": filter}); !strings.Contains(text, asset) {
		t.Errorf("the owner's own filter does not find it: %s", text)
	}
}

// TestIssue3157_EachListFiltersOnItsOwnValueAndAProjects covers criterion 5's
// filter on every kind with a list, in both forms, beside the route the
// portal's lists read with the filter their address keeps.
func TestIssue3157_EachListFiltersOnItsOwnValueAndAProjects(t *testing.T) {
	g := newGroup3157(t)
	code := "ACME-" + g.stamp
	project := project2892(t, g.admin, "Acme delivery", "")
	g.admin.call("manage_project", map[string]any{"command": "update", "project": project, "add_group": g.key, "attributes": g.code(code)})
	byKind := map[string][]item3157{}
	for _, label := range []string{"own", "linked", "loose"} {
		for _, it := range items3157(t, g.admin, label) {
			byKind[it.kind] = append(byKind[it.kind], it)
			switch label {
			case "own":
				it.set(g.admin, map[string]any{"add_group": g.key, "attributes": g.code(code)})
			case "linked":
				link2990(t, g.admin, project, filed2990{kind: it.kind, link: it.id})
			}
		}
	}
	for kind, items := range byKind {
		own, linked, loose := items[0], items[1], items[2]
		if own.listing != nil {
			for form, filter := range map[string]any{
				"an object":        map[string]any{g.at("billing-code"): code},
				"a string of JSON": fmt.Sprintf(`{%q: {"op": "is", "value": %q}}`, g.at("billing-code"), strings.ToLower(code)),
			} {
				text := text2892(g.admin.call(own.tool, with3157(own.listing, map[string]any{"attributes": filter})))
				if !strings.Contains(text, own.shows) || !strings.Contains(text, linked.shows) || strings.Contains(text, loose.shows) {
					t.Errorf("%s list by %s: own %v, linked %v, loose %v", kind, form, strings.Contains(text, own.shows), strings.Contains(text, linked.shows), strings.Contains(text, loose.shows))
				}
			}
		}
		status, got := g.admin.rest(http.MethodGet, "/api/v1/portal/attribute-matches?kind="+kind+"&attr="+url.QueryEscape(g.at("billing-code")+":is:"+code), nil)
		matches, _ := got["items"].(map[string]any)
		if status != http.StatusOK || matches[own.id] == nil || matches[linked.id] == nil || matches[loose.id] != nil {
			t.Errorf("the portal's %s list: %d %v", kind, status, got)
		}
		if through := text2892(matches[linked.id]); !strings.Contains(through, project) {
			t.Errorf("the linked %s does not say it came through the project: %s", kind, through)
		}
		if through := text2892(matches[own.id]); strings.Contains(through, project) {
			t.Errorf("the %s holding the code says it came through the project: %s", kind, through)
		}
	}
}

// TestIssue3157_AnAssetWithACodeOfItsOwnIsWorkWithThatCode covers criterion 6:
// the All work page, search by the filter and search by words, each saying
// the asset holds the value itself and the other came through its project.
func TestIssue3157_AnAssetWithACodeOfItsOwnIsWorkWithThatCode(t *testing.T) {
	g := newGroup3157(t)
	code := "ACME-" + g.stamp
	own, linked := saveAsset1787(t, g.lead, "text/markdown", "# Logo "+g.stamp), saveAsset1787(t, g.lead, "text/markdown", "# Banner "+g.stamp)
	g.lead.call("manage_asset", map[string]any{"action": "update", "asset_id": own, "add_group": g.key, "attributes": g.code(code)})
	project := g.project(t, "Acme website", "", map[string]any{"billing-code": code})
	g.lead.call("manage_project", map[string]any{"command": "link", "project": project, "kind": "asset", "item": linked})

	status, work := g.lead.rest(http.MethodGet, "/api/v1/portal/attribute-work?attr="+url.QueryEscape(g.at("billing-code")+":is:"+code), nil)
	items, _ := work["items"].(map[string]any)
	assets, _ := items["asset"].([]any)
	through := map[string]string{}
	for _, raw := range assets {
		it, _ := raw.(map[string]any)
		reasons, _ := it["reasons"].([]any)
		if len(reasons) == 0 {
			t.Fatalf("%v does not say how it matched", it["id"])
		}
		r, _ := reasons[0].(map[string]any)
		through[asString(it["id"])] = asString(r["project"])
	}
	if want := map[string]string{own: "", linked: project}; status != http.StatusOK || !maps.Equal(through, want) {
		t.Errorf("the All work page: %d, assets through %v, want %v", status, through, want)
	}

	for name, args := range map[string]map[string]any{
		"the filter": {"attributes": map[string]any{g.at("billing-code"): code}, "limit": 50},
		"words":      {"intent": code, "limit": 50},
	} {
		args["purpose"] = purpose3156
		text := g.lead.callText2878("search", args)
		if !strings.Contains(text, own) || !strings.Contains(text, linked) {
			t.Errorf("search by %s does not find both assets: %s", name, text)
		}
		if !strings.Contains(text, "Billing code "+code+", through Acme website") || strings.Count(text, "Billing code "+code) <= strings.Count(text, "Billing code "+code+", through") {
			t.Errorf("search by %s does not mark the asset's own value and the project's: %s", name, text)
		}
	}
}

// TestIssue3157_DeletingAnItemDeletesItsValues covers criterion 7 on each
// kind, with the count of items on Settings > Attributes. An asset, a
// collection and a file go to Trash, where they keep their values unseen and
// uncounted until they are restored or removed for good (#3584).
func TestIssue3157_DeletingAnItemDeletesItsValues(t *testing.T) {
	g := newGroup3157(t)
	uses := func(kind string) float64 {
		_, got := g.admin.rest(http.MethodGet, "/api/v1/admin/attribute-groups", nil)
		groups, _ := got["groups"].([]any)
		for _, raw := range groups {
			if group, _ := raw.(map[string]any); group["key"] == g.key {
				by, _ := group["uses"].(map[string]any)
				n, _ := by[kind].(float64)
				return n
			}
		}
		t.Fatalf("Settings > Attributes does not list the group")
		return 0
	}
	deletion := map[string]string{"asset": "delete", "collection": "delete_collection", "automation": "delete", "application": "delete", "site": "delete", "prompt": "delete", "resource": "delete"}
	for _, it := range items3157(t, g.admin, "delete") {
		if deletion[it.kind] == "" {
			continue
		}
		it.set(g.admin, map[string]any{"add_group": g.key, "attributes": g.code("GONE-" + g.stamp)})
		before := uses(it.kind)
		verb := "command"
		if _, byAction := it.update["action"]; byAction {
			verb = "action"
		}
		g.admin.call(it.tool, with3157(it.update, map[string]any{verb: deletion[it.kind]}))
		if after := uses(it.kind); before != 1 || after != 0 {
			t.Errorf("Settings > Attributes counts %v %s items before the deletion and %v after", before, it.kind, after)
		}
	}
	db := issue2257DB(t)
	var left string
	if err := db.QueryRowContext(t.Context(), `SELECT COALESCE(string_agg(item_kind, ' ' ORDER BY item_kind), '') FROM item_attribute_values WHERE text_value LIKE '%' || $1 || '%'`, "GONE-"+g.stamp).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != "asset collection resource" {
		t.Errorf("values are left of these deleted items: %q; want those of the asset, the collection and the file in Trash", left)
	}
}

// TestIssue3157_AMovedFolderKeepsItsAttributes: a folder is the same folder
// after it is moved, and its values go with it.
func TestIssue3157_AMovedFolderKeepsItsAttributes(t *testing.T) {
	g := newGroup3157(t)
	folder := files3157(t, g.admin, "move")[1]
	folder.set(g.admin, map[string]any{"add_group": g.key, "attributes": g.code("ACME-" + g.stamp)})
	was := strings.TrimPrefix(folder.id, "global/")
	to := was + "-renamed"
	if status, body := g.admin.rest(http.MethodPost, "/api/v1/resources/folders/move", jsonBody(t, map[string]any{"scope": "global", "from": was, "to": to})); status/100 != 2 {
		t.Fatalf("renaming the folder: %d %v", status, body)
	}
	moved := folder
	moved.id, moved.get = "global/"+to, map[string]any{"action": "list", "scope": "global", "path": to}
	if got := g.held(g.admin, moved); !slices.Equal(got["billing-code"], []string{"ACME-" + g.stamp}) {
		t.Errorf("after the move the folder holds %v", got)
	}
}

// TestIssue3157_NoPublicLinkOrExternalPersonShowsAValue covers the nevers on
// who is shown a value: a public link to an asset, and someone of an external
// persona it is shared with.
func TestIssue3157_NoPublicLinkOrExternalPersonShowsAValue(t *testing.T) {
	g := newGroup3157(t)
	code := "PRIVATE-" + g.stamp
	asset := saveAsset1787(t, g.admin, "text/markdown", "# Shared "+g.stamp)
	g.admin.call("manage_asset", map[string]any{"action": "update", "asset_id": asset, "add_group": g.key, "attributes": g.code(code)})
	canary := map[string]string{"billing code": code}

	shared := g.admin.call("manage_asset", map[string]any{"action": "share", "asset_id": asset, "access_mode": "public", "permission": "viewer", "expires_in": "1h"})
	link := asString(shared["share_url"])
	if link == "" {
		t.Fatalf("the share carries no link: %v", shared)
	}
	for _, at := range []string{link, link + "/content"} {
		status, body := anonymousGet(t, at)
		if status != http.StatusOK {
			t.Fatalf("the public link: %d %s", status, body)
		}
		noCanary(t, "the public link", []byte(body), canary)
	}

	_, email, person := issue2257ExternalAccount(t, g.admin, "acc-3157", nil)
	issue2290Share(t, g.admin, asset, map[string]any{"shared_with_email": email})
	status, opened := person.do(t, http.MethodGet, "/api/v1/portal/assets/"+asset, nil)
	if status != http.StatusOK {
		t.Fatalf("the external person does not open the asset: %d %v", status, opened)
	}
	noCanary(t, "the asset", []byte(text2892(opened)), canary)
	for path, body := range map[string]any{
		"item-attributes?kind=asset&id=" + asset:                                             nil,
		"attribute-groups?kind=asset":                                                        nil,
		"attribute-matches?kind=asset&attr=" + url.QueryEscape(g.at("billing-code")+":set:"): nil,
		"attribute-work?attr=" + url.QueryEscape(g.at("billing-code")+":is:"+code):           nil,
		"attribute-values": map[string]any{"kind": "asset", "ids": []any{asset}},
	} {
		method := http.MethodGet
		if body != nil {
			method = http.MethodPost
		}
		_, got := person.do(t, method, "/api/v1/portal/"+path, body)
		if text := text2892(got); strings.Contains(text, g.key) && !strings.Contains(path, "attr=") {
			t.Errorf("%s names the group to an external person: %s", path, text)
		}
		if !strings.Contains(path, code) {
			noCanary(t, path, []byte(text2892(got)), canary)
		}
	}
}

// TestIssue3157_AConnectionsAttributesReadNoneOfItsConfiguration covers the
// kinds with no tool of their own, held in the portal alone: a knowledge page,
// and a connection and a webhook source, which administrators alone read and
// whose credentials are in no answer about their attributes.
func TestIssue3157_AConnectionsAttributesReadNoneOfItsConfiguration(t *testing.T) {
	admin, lead := connect(t), connectAs(t, keyOwner2892)
	stamp := unique1579()
	key := defineGroup3156(t, admin, "Service "+stamp, []string{"connection", "webhook_source", "knowledge_page"}, map[string]any{"label": "Billing code", "type": "text"})

	secret := "acc3157secret" + strings.ToLower(stamp)
	connection := "acc-3157-" + strings.ToLower(stamp)
	config := fixtureConnectionConfig(connection, "")
	config["credential"] = secret
	at := "/api/v1/admin/connection-instances/api/" + connection
	if status, out := admin.rest(http.MethodPut, at, jsonBody(t, map[string]any{"config": config, "description": "Acceptance #3157"})); status/100 != 2 {
		t.Fatalf("saving the connection: %d %v", status, out)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, at, http.NoBody) })
	source := issue1870Name("acc-3157")
	issue1870Create(t, admin, issue1870HMAC(source, secret, map[string]any{}))
	status, saved := admin.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{
		"slug": "acceptance-3157-" + strings.ToLower(stamp), "title": "Acceptance 3157 " + stamp, "body": "How the service is billed.", "force_new": true,
	}))
	page := asString(saved["id"])
	if status/100 != 2 || page == "" {
		t.Fatalf("creating the page: %d %v", status, saved)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+page, http.NoBody) })

	for kind, id := range map[string]string{"connection": "api/" + connection, "webhook_source": source, "knowledge_page": page} {
		it := item3157{kind: kind, id: id}
		status, card := admin.rest(http.MethodPatch, it.portal(), jsonBody(t, map[string]any{"add_group": key, "attributes": map[string]any{key: map[string]any{"billing-code": "ACME-" + stamp}}}))
		if status != http.StatusOK || !strings.Contains(text2892(card), "ACME-"+stamp) {
			t.Errorf("setting the %s's code in the portal: %d %v", kind, status, card)
		}
		noCanary(t, "the "+kind, []byte(text2892(card)), map[string]string{"credential": secret})
		if kind == "knowledge_page" {
			continue
		}
		if status, body := lead.rest(http.MethodGet, it.portal(), nil); status != http.StatusNotFound {
			t.Errorf("someone who is no administrator reads the %s's attributes: %d %v", kind, status, body)
		}
	}
	_, work := admin.rest(http.MethodGet, "/api/v1/portal/attribute-work?attr="+url.QueryEscape(key+".billing-code:is:ACME-"+stamp), nil)
	text := text2892(work)
	if !strings.Contains(text, connection) || !strings.Contains(text, source) || !strings.Contains(text, page) {
		t.Errorf("the All work page does not list all three: %s", text)
	}
	noCanary(t, "the All work page", []byte(text), map[string]string{"credential": secret})
}
