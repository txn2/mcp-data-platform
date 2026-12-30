//go:build integration

package acceptance

import (
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3156: attribute groups replace project fields, and work is
// found by the values they hold. An administrator defines a group; a lead adds
// it to the projects it fits and fills it in; the list, search and the All
// work page find every project holding a value and what is linked to it, for
// the people who can open both. A managers-only value reaches leads and
// administrators alone, and no value is in an audit row.
//
// Wire forms: manage_project attributes is sent as an object, as a string of
// JSON, and inside it one value as a string, a number and a boolean, several
// as an array, and a labelled entry as an object; the attributes filter of
// manage_project list and of search is sent as an object and as a string of
// JSON, its tests as a plain value and as an object of op, value, from and to;
// add_group and remove_group are strings and clear_values a boolean. The admin
// routes under /api/v1/admin/attribute-groups and PATCH
// /api/v1/portal/item-attributes take JSON objects; attribute-matches,
// attribute-work and the portal's search take repeated attr parameters in the
// query.

// group3156 is a deployment's Client project group, under a name of its own.
type group3156 struct {
	admin, lead, member, outsider *client
	key, stamp                    string
}

// newGroup3156 defines criterion 1's group.
func newGroup3156(t *testing.T) group3156 {
	t.Helper()
	g := group3156{
		admin: connectAs(t, keyAdmin2604), lead: connectAs(t, keyOwner2892),
		member: connectAs(t, keyPeer2892), outsider: connectAs(t, keyOutsider2892), stamp: unique1579(),
	}
	g.key = defineGroup3156(t, g.admin, "Client project "+g.stamp, []string{"project"},
		map[string]any{"label": "Billing code", "type": "text", "show_in_lists": true},
		map[string]any{"label": "Client contact", "type": "person"},
		map[string]any{"label": "Email", "type": "email", "multiple": true},
		map[string]any{"label": "Phone numbers", "type": "phone", "multiple": true},
		map[string]any{"label": "Initial engagement date", "type": "date"},
		map[string]any{"label": "Rate", "type": "money", "visibility": "managers", "show_in_lists": true},
		map[string]any{"label": "Seats", "type": "whole_number"},
		map[string]any{"label": "Public", "type": "yes_no"},
		map[string]any{"label": "Service level", "type": "choice", "options": []any{
			map[string]any{"label": "Standard", "aliases": []any{}},
			map[string]any{"label": "Priority", "aliases": []any{"Prio"}},
			map[string]any{"label": "Gold", "aliases": []any{}},
		}},
	)
	return g
}

// defineGroup3156 saves a group with its attributes and answers its key. Its
// attributes are retired at the end: the items that hold its values stay.
func defineGroup3156(t *testing.T, admin *client, label string, kinds []string, attributes ...map[string]any) string {
	t.Helper()
	status, saved := admin.rest(http.MethodPost, "/api/v1/admin/attribute-groups", jsonBody(t, map[string]any{
		"label": label, "description": "Acceptance #3156", "visibility": "readers", "kinds": kinds, "new": true,
	}))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("creating the group %s: %d %v", label, status, saved)
	}
	key := asString(saved["key"])
	if key == "" || saved["on_every_project"] != false {
		t.Fatalf("the group as saved: %v", saved)
	}
	for _, a := range attributes {
		in := maps.Clone(a)
		in["new"] = true
		status, got := admin.rest(http.MethodPost, "/api/v1/admin/attribute-groups/"+key+"/attributes", jsonBody(t, in))
		if status != http.StatusOK && status != http.StatusCreated {
			t.Fatalf("adding %v: %d %v", a["label"], status, got)
		}
		at := "/api/v1/admin/attribute-groups/" + key + "/attributes/" + asString(got["key"])
		t.Cleanup(func() {
			delete(in, "new")
			in["retired"] = true
			if a["options"] != nil {
				in["options"] = optionsNow3156(t, admin, key, asString(got["key"])) // a criterion may have merged some
			}
			if status, out := admin.rest(http.MethodPut, at, jsonBody(t, in)); status != http.StatusOK {
				t.Errorf("retiring %v: %d %v", in["label"], status, out)
			}
		})
	}
	return key
}

// optionsNow3156 is an attribute's options as the administrator's list has them.
func optionsNow3156(t *testing.T, admin *client, group, attribute string) []any {
	t.Helper()
	_, all := admin.rest(http.MethodGet, "/api/v1/admin/attribute-groups", nil)
	groups, _ := all["groups"].([]any)
	for _, g := range groups {
		if asMap(g)["key"] != group {
			continue
		}
		attributes, _ := asMap(g)["attributes"].([]any)
		for _, a := range attributes {
			if asMap(a)["key"] == attribute {
				options, _ := asMap(a)["options"].([]any)
				return options
			}
		}
	}
	t.Errorf("the administrator's list has no %s.%s", group, attribute)
	return nil
}

// at is an attribute's address: the group's key and its own.
func (g group3156) at(attribute string) string { return g.key + "." + attribute }

// project is a new project holding the group and these values.
func (g group3156) project(t *testing.T, name, parent string, values map[string]any) string {
	t.Helper()
	id := project2892(t, g.lead, name, parent)
	args := map[string]any{"command": "update", "project": id, "add_group": g.key}
	if values != nil {
		args["attributes"] = map[string]any{g.key: values}
	}
	g.lead.call("manage_project", args)
	return id
}

// join makes the member a Member of project.
func (g group3156) join(project string) {
	g.lead.call("manage_project", map[string]any{"command": "set_member", "project": project, "email": emailPeer2892, "role": "member"})
}

// group is a group of a manage_project get, nil when it is absent.
func groupOf3156(got map[string]any, key string) map[string]any {
	// A project answers its card; every other item its groups.
	groups, ok := got["attributes"].([]any)
	if card, isCard := got["attributes"].(map[string]any); !ok && isCard {
		groups, _ = card["groups"].([]any)
	}
	for _, raw := range groups {
		if g, _ := raw.(map[string]any); g["key"] == key {
			return g
		}
	}
	return nil
}

// values is each attribute of a group as a person reads it: its entries' text,
// with a label before the ones that carry one.
func values3156(group map[string]any) map[string][]string {
	out := map[string][]string{}
	list, _ := group["attributes"].([]any)
	for _, raw := range list {
		a, _ := raw.(map[string]any)
		texts := []string{}
		entries, _ := a["values"].([]any)
		for _, rawEntry := range entries {
			e, _ := rawEntry.(map[string]any)
			text := asString(e["text"])
			if l := asString(e["label"]); l != "" {
				text = l + " " + text
			}
			texts = append(texts, text)
		}
		out[asString(a["key"])] = texts
	}
	return out
}

func (g group3156) get(c *client, project string) map[string]any {
	return c.call("manage_project", map[string]any{"command": "get", "project": project})
}

// refused calls a tool and returns the refusal, failing when it went through.
func refused3156(t *testing.T, c *client, tool string, args map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw(tool, args)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if !res.IsError {
		t.Fatalf("%s %v went through: %s", tool, args, text)
	}
	return feedbackAsk3196.ReplaceAllString(text, "")
}

// purpose3156 is why these criteria search.
const purpose3156 = "Finding the work that holds a billing code for a client review."

// rate3156 is a managers-only value no one else may meet, and no earlier run
// has searched for.
func rate3156() string {
	return fmt.Sprintf("%d.37", 10_000_000+time.Now().UnixMicro()%80_000_000)
}

// TestIssue3156_AGroupIsAddedAndFilledInByForm covers criteria 1, 2 and 9: the
// group is defined, a lead adds and fills it in every JSON form, and a project
// without the group shows none of it.
func TestIssue3156_AGroupIsAddedAndFilledInByForm(t *testing.T) {
	g := newGroup3156(t)
	contact := "contact-" + g.stamp + "@example.com"
	if status, out := g.admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{"email": contact, "personas": []string{}})); !succeeded(status) {
		t.Fatalf("adding the contact to People: %d %v", status, out)
	}
	a := g.project(t, "Acme website", "", map[string]any{
		"billing-code": "ACME-2041", "client-contact": contact,
		"email":                   []any{"dana@example.com", map[string]any{"value": "ap@example.com", "label": "Accounts"}},
		"phone-numbers":           []any{map[string]any{"value": "+1 415 555 0134", "label": "Mobile"}, map[string]any{"value": "+1 (415) 555-0100", "label": "Office"}},
		"initial-engagement-date": "2026-02-03", "seats": 40, "public": true, "service-level": "prio",
		"rate": map[string]any{"amount": "185.00", "currency": "USD"},
	})
	group := groupOf3156(g.get(g.lead, a), g.key)
	if group == nil {
		t.Fatalf("manage_project get does not carry the group")
	}
	got := values3156(group)
	for key, want := range map[string][]string{
		"billing-code": {"ACME-2041"}, "email": {"dana@example.com", "Accounts ap@example.com"},
		"phone-numbers": {"Mobile +1 415 555 0134", "Office +1 (415) 555-0100"}, "service-level": {"Priority"},
	} {
		if !slices.Equal(got[key], want) {
			t.Errorf("%s = %v, want %v", key, got[key], want)
		}
	}
	for _, key := range []string{"client-contact", "initial-engagement-date", "seats", "public", "rate"} {
		if len(got[key]) != 1 {
			t.Errorf("%s = %v, want one value", key, got[key])
		}
	}

	// The whole argument as a string of JSON, and one value as a string.
	g.lead.call("manage_project", map[string]any{"command": "update", "project": a, "attributes": fmt.Sprintf(`{%q: {"billing-code": "ACME-2042", "email": "one@example.com"}}`, g.key)})
	got = values3156(groupOf3156(g.get(g.lead, a), g.key))
	if !slices.Equal(got["billing-code"], []string{"ACME-2042"}) || !slices.Equal(got["email"], []string{"one@example.com"}) {
		t.Errorf("after a string of JSON: %v", got)
	}

	b := project2892(t, g.lead, "Warehouse migration", "")
	if got := g.get(g.lead, b); groupOf3156(got, g.key) != nil || strings.Contains(text2892(got), "Billing code") {
		t.Errorf("a project without the group shows it: %s", text2892(got))
	}
	_, card := g.lead.rest(http.MethodGet, "/api/v1/portal/item-attributes?kind=project&id="+b, nil)
	if groupIn3156(card["groups"], g.key) || !groupIn3156(card["addable"], g.key) {
		t.Errorf("the portal offers the group to add and does not show it: %v", card)
	}
	if text := text2892(g.lead.call("manage_project", map[string]any{"command": "attributes"})); !strings.Contains(text, g.key) || !strings.Contains(text, "billing-code") {
		t.Errorf("command=attributes does not list the group: %s", text)
	}
	if text := refused3156(t, g.lead, "manage_project", map[string]any{"command": "fields"}); !strings.Contains(text, "fields") {
		t.Errorf("the removed command: %s", text)
	}

	// A name like one in use is answered with it, and nothing is created.
	status, alike := g.admin.rest(http.MethodPost, "/api/v1/admin/attribute-groups/"+g.key+"/attributes", jsonBody(t, map[string]any{"label": "Billing codes", "type": "text"}))
	if status != http.StatusConflict || !strings.Contains(text2892(alike), "Billing code") {
		t.Errorf("a name like one in use: %d %v", status, alike)
	}
}

func groupIn3156(list any, key string) bool {
	groups, _ := list.([]any)
	return slices.ContainsFunc(groups, func(raw any) bool {
		g, _ := raw.(map[string]any)
		return g["key"] == key
	})
}

// TestIssue3156_AManagersOnlyValueReachesManagersAlone covers criteria 3, 13
// and 14: a Member is shown neither the value nor that there is one, is
// refused a filter on it in the words of an attribute that does not exist, and
// no audit row, notification, index or other table holds it.
func TestIssue3156_AManagersOnlyValueReachesManagersAlone(t *testing.T) {
	g := newGroup3156(t)
	rate := rate3156()
	a := g.project(t, "Acme website", "", map[string]any{"billing-code": "ACME-" + g.stamp, "rate": rate + " USD"})
	g.join(a)

	for name, c := range map[string]*client{"the lead": g.lead, "an administrator": g.admin} {
		if got := values3156(groupOf3156(g.get(c, a), g.key)); len(got["rate"]) != 1 {
			t.Errorf("%s does not see the rate: %v", name, got)
		}
	}
	canary := map[string]string{"rate": rate}
	seen := values3156(groupOf3156(g.get(g.member, a), g.key))
	if _, there := seen["rate"]; there || !slices.Equal(seen["billing-code"], []string{"ACME-" + g.stamp}) {
		t.Errorf("a Member reads %v", seen)
	}
	for name, path := range map[string]string{
		"the project":       "/api/v1/portal/projects/" + a,
		"the projects list": "/api/v1/portal/projects",
		"the Details tab":   "/api/v1/portal/item-attributes?kind=project&id=" + a,
		"the filter menu":   "/api/v1/portal/attribute-groups?kind=project",
	} {
		status, body := g.member.rest(http.MethodGet, path, nil)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", name, status, body)
		}
		noCanary(t, name, []byte(text2892(body)), canary)
		if strings.Contains(text2892(body), `"rate"`) {
			t.Errorf("%s names the Rate attribute to a Member", name)
		}
	}

	// A filter on it, in every place one is taken.
	byRate := map[string]any{g.at("rate"): rate + " USD"}
	unknown := map[string]any{g.at("no-such"): "1"}
	for name, ask := range map[string]func(filter map[string]any) string{
		"manage_project list": func(f map[string]any) string {
			return refused3156(t, g.member, "manage_project", map[string]any{"command": "list", "attributes": f})
		},
		"search": func(f map[string]any) string {
			return refused3156(t, g.member, "search", map[string]any{"attributes": f, "purpose": purpose3156})
		},
	} {
		text := ask(byRate)
		noCanary(t, name+"'s refusal", []byte(text), canary)
		if want := strings.ReplaceAll(ask(unknown), "no-such", "rate"); text != want {
			t.Errorf("%s: refused a managers-only attribute with %q and an unknown one with %q", name, text, want)
		}
	}
	for _, path := range []string{"attribute-matches?kind=project&", "attribute-work?", "search?"} {
		status, body := g.member.rest(http.MethodGet, "/api/v1/portal/"+path+"attr="+url.QueryEscape(g.at("rate")+":set:"), nil)
		if status != http.StatusBadRequest {
			t.Errorf("%s: a filter on the rate answered a Member %d %v", path, status, body)
		}
	}
	if text := text2892(g.lead.call("manage_project", map[string]any{"command": "list", "attributes": byRate})); !strings.Contains(text, a) {
		t.Errorf("a lead's filter on the rate does not find the project: %s", text)
	}
	// The refused write names the attribute, not the value.
	text := refused2892(t, g.lead, map[string]any{"command": "update", "project": a, "attributes": map[string]any{g.key: map[string]any{"rate": rate}}})
	if !strings.Contains(text, "Rate") {
		t.Errorf("the refusal does not name the attribute: %s", text)
	}
	noCanary(t, "the refusal", []byte(text), canary)
	refusedRows2892(t, g.admin, g.lead.sessionID)
	// Another rate: the one it holds, sent again, changes nothing (#3711).
	rate = rate3156()
	canary["rate changed"] = rate
	portalWrite := map[string]any{"attributes": map[string]any{g.key: map[string]any{"rate": rate + " USD"}}}
	if status, body := g.lead.rest(http.MethodPatch, "/api/v1/portal/item-attributes?kind=project&id="+a, jsonBody(t, portalWrite)); status != http.StatusOK {
		t.Fatalf("setting the rate in the portal: %d %v", status, body)
	}
	pollUntil(t, "an audit row of the portal's change", 30*time.Second, func() (bool, string) {
		rows := text2892(g.admin.list("/api/v1/admin/audit/events?tool_name=attributes&per_page=50"))
		return strings.Contains(rows, `"attributes_set":["`+g.at("rate")+`"]`), rows
	})
	for _, value := range canary {
		for table, row := range holding3156(t, value) {
			t.Errorf("the table %s holds the rate: %.300s", table, row)
		}
	}
	noCanary(t, "the server log", []byte(platformLogs2709(t)), canary)
	// Last, since the searcher's own words are kept as what they searched for.
	if text := g.member.callText2878("search", map[string]any{"intent": rate, "purpose": purpose3156}); strings.Contains(text, a) {
		t.Errorf("a Member's text search finds the project by its rate: %s", text)
	}
}

// holding3156 is the tables of the platform's database, other than the one
// attribute values are kept in, with a row holding text, and one such row.
func holding3156(t *testing.T, text string) map[string]string {
	t.Helper()
	db, err := sql.Open("postgres", issue1694DevDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close() //nolint:errcheck // test
	rows, err := db.QueryContext(t.Context(), `SELECT c.table_name FROM information_schema.tables c
		WHERE c.table_schema = 'public' AND c.table_type = 'BASE TABLE' AND c.table_name <> 'item_attribute_values'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil || !slices.Contains(tables, "audit_logs") {
		t.Fatalf("reading the tables: %v %v", tables, err)
	}
	out := map[string]string{}
	for _, name := range tables {
		var row string
		// #nosec G201 -- a table name the database answered
		err := db.QueryRowContext(t.Context(), fmt.Sprintf(`SELECT t::text FROM %q t WHERE strpos(t::text, $1) > 0 LIMIT 1`, name), text).Scan(&row)
		if err == nil {
			out[name] = row
		} else if err != sql.ErrNoRows {
			t.Fatalf("searching %s: %v", name, err)
		}
	}
	return out
}

// TestIssue3156_ABadValueIsRefusedNamingItsAttribute covers criterion 4.
func TestIssue3156_ABadValueIsRefusedNamingItsAttribute(t *testing.T) {
	g := newGroup3156(t)
	a := g.project(t, "Acme website", "", nil)
	for label, values := range map[string]map[string]any{
		"Email": {"email": "dana at example"}, "Phone numbers": {"phone-numbers": "415 555 0134"},
		"Service level": {"service-level": "Platinum"}, "Rate": {"rate": "185.00"}, "Billing code": {"billing-code": credential2892},
	} {
		text := refused2892(t, g.lead, map[string]any{"command": "update", "project": a, "attributes": map[string]any{g.key: values}})
		if !strings.Contains(text, label) || strings.Contains(text, "2892acceptance") {
			t.Errorf("%s: refused with %q", label, text)
		}
	}
	for key, held := range values3156(groupOf3156(g.get(g.lead, a), g.key)) {
		if len(held) != 0 {
			t.Errorf("a refused write left %s = %v", key, held)
		}
	}
}

// TestIssue3156_RemovingAGroupKeepsItsValues covers criterion 7, and that
// clearing them is a lead's alone.
func TestIssue3156_RemovingAGroupKeepsItsValues(t *testing.T) {
	g := newGroup3156(t)
	a := g.project(t, "Acme website", "", map[string]any{"billing-code": "ACME-2041"})
	g.join(a)
	update := func(c *client, more map[string]any) {
		args := map[string]any{"command": "update", "project": a}
		maps.Copy(args, more)
		c.call("manage_project", args)
	}
	update(g.lead, map[string]any{"remove_group": g.key})
	if groupOf3156(g.get(g.lead, a), g.key) != nil {
		t.Error("a removed group is still shown")
	}
	if text := text2892(g.lead.call("manage_project", map[string]any{"command": "list", "attributes": map[string]any{g.at("billing-code"): "ACME-2041"}})); strings.Contains(text, a) {
		t.Error("a removed group's value still finds the project")
	}
	update(g.lead, map[string]any{"add_group": g.key})
	if got := values3156(groupOf3156(g.get(g.lead, a), g.key)); !slices.Equal(got["billing-code"], []string{"ACME-2041"}) {
		t.Errorf("adding the group back shows %v", got["billing-code"])
	}
	refused2892(t, g.member, map[string]any{"command": "update", "project": a, "remove_group": g.key, "clear_values": true})
	update(g.lead, map[string]any{"remove_group": g.key, "clear_values": true})
	update(g.lead, map[string]any{"add_group": g.key})
	if got := values3156(groupOf3156(g.get(g.lead, a), g.key)); len(got["billing-code"]) != 0 {
		t.Errorf("cleared values came back: %v", got["billing-code"])
	}
}

// TestIssue3156_OptionsAreRetiredAndMerged covers criterion 8.
func TestIssue3156_OptionsAreRetiredAndMerged(t *testing.T) {
	g := newGroup3156(t)
	a := g.project(t, "Acme website", "", map[string]any{"service-level": "Gold"})
	b := g.project(t, "Acme app", "", map[string]any{"service-level": "Standard"})
	at := "/api/v1/admin/attribute-groups/" + g.key + "/attributes/service-level"
	if status, body := g.admin.rest(http.MethodPut, at, jsonBody(t, map[string]any{"label": "Service level", "type": "choice", "visibility": "readers", "options": []any{
		map[string]any{"key": "gold", "label": "Gold", "aliases": []any{}, "retired": true},
	}})); status != http.StatusOK {
		t.Fatalf("retiring an option: %d %v", status, body)
	}
	level := func(project string) []string {
		return values3156(groupOf3156(g.get(g.lead, project), g.key))["service-level"]
	}
	if !slices.Equal(level(a), []string{"Gold"}) {
		t.Errorf("the project holding the retired option shows %v", level(a))
	}
	refused2892(t, g.lead, map[string]any{"command": "update", "project": b, "attributes": map[string]any{g.key: map[string]any{"service-level": "Gold"}}})

	if status, body := g.admin.rest(http.MethodPost, at+"/merge", jsonBody(t, map[string]any{"from": "standard", "into": "priority"})); status != http.StatusOK {
		t.Fatalf("merging: %d %v", status, body)
	}
	if !slices.Equal(level(b), []string{"Priority"}) {
		t.Errorf("after the merge the project holds %v", level(b))
	}
	g.lead.call("manage_project", map[string]any{"command": "update", "project": a, "attributes": map[string]any{g.key: map[string]any{"service-level": "standard"}}})
	if !slices.Equal(level(a), []string{"Priority"}) {
		t.Errorf("the merged option's spelling wrote %v", level(a))
	}
}

// work3156 is criterion 10's work: project A with a linked site and asset, its
// sub-project A1 with a linked application, and another project with its own.
type work3156 struct {
	group3156
	code, a, a1, site, asset, app, other, otherAsset string
}

func newWork3156(t *testing.T) work3156 {
	t.Helper()
	g := newGroup3156(t)
	w := work3156{group3156: g, code: "ACME-" + g.stamp, site: "acc3156-" + g.stamp, app: "acc3156-app-" + g.stamp}
	w.a = g.project(t, "Acme website", "", map[string]any{"billing-code": w.code, "initial-engagement-date": "2026-02-03", "rate": "185.00 USD"})
	w.a1 = project2892(t, g.lead, "Acme shop", w.a)
	w.other = g.project(t, "Globex website", "", map[string]any{"billing-code": "GLOBEX-" + g.stamp, "initial-engagement-date": "2025-06-01"})
	g.lead.call("manage_site", map[string]any{"command": "create", "name": w.site, "description": "Acceptance #3156"})
	t.Cleanup(func() { _, _, _ = g.admin.callRaw("manage_site", map[string]any{"command": "delete", "site": w.site}) })
	g.lead.call("manage_application", map[string]any{"command": "create", "name": w.app, "description": "Acceptance #3156"})
	t.Cleanup(func() {
		_, _, _ = g.admin.callRaw("manage_application", map[string]any{"command": "delete", "application": w.app})
	})
	w.asset = saveAsset1787(t, g.lead, "text/markdown", "# Logo "+g.stamp)
	w.otherAsset = saveAsset1787(t, g.lead, "text/markdown", "# Globex "+g.stamp)
	for _, l := range [][3]string{{w.a, "site", w.site}, {w.a, "asset", w.asset}, {w.a1, "application", w.app}, {w.other, "asset", w.otherAsset}} {
		g.lead.call("manage_project", map[string]any{"command": "link", "project": l[0], "kind": l[1], "item": l[2]})
	}
	return w
}

// TestIssue3156_AllWorkWithAValue covers criterion 10: A, its sub-project and
// everything linked to them, each with the project it comes through.
func TestIssue3156_AllWorkWithAValue(t *testing.T) {
	w := newWork3156(t)
	at := "/api/v1/portal/attribute-work?attr=" + url.QueryEscape(w.at("billing-code")+":is:"+w.code)
	status, got := w.lead.rest(http.MethodGet, at, nil)
	if status != http.StatusOK {
		t.Fatalf("the All work page: %d %v", status, got)
	}
	items, _ := got["items"].(map[string]any)
	for kind, want := range map[string]map[string]string{
		"project": {w.a: "", w.a1: w.a}, "site": {w.site: w.a}, "asset": {w.asset: w.a}, "application": {w.app: w.a1},
	} {
		through := map[string]string{}
		list, _ := items[kind].([]any)
		for _, raw := range list {
			it, _ := raw.(map[string]any)
			reasons, _ := it["reasons"].([]any)
			if len(reasons) == 0 {
				t.Errorf("%s %v does not say how it matched", kind, it["id"])
				continue
			}
			r, _ := reasons[0].(map[string]any)
			through[asString(it["id"])] = asString(r["project"])
		}
		if !maps.Equal(through, want) {
			t.Errorf("%s through %v, want %v", kind, through, want)
		}
	}
	if text := text2892(got); strings.Contains(text, w.other) || strings.Contains(text, w.otherAsset) {
		t.Errorf("work of another billing code is listed: %s", text)
	}
	_, own := w.lead.rest(http.MethodGet, at+"&sub_projects=false", nil)
	if text := text2892(own); strings.Contains(text, w.a1) || !strings.Contains(text, w.site) {
		t.Errorf("without sub-projects: %s", text)
	}
	_, none := w.outsider.rest(http.MethodGet, at, nil)
	if text := text2892(none["items"]); strings.Contains(text, w.a) || strings.Contains(text, w.site) || strings.Contains(text, w.app) {
		t.Errorf("someone on no team is shown %s", text)
	}
}

// TestIssue3156_SearchFindsWorkByAValue covers criterion 11, with the filter
// in both forms and as words, and the portal's search.
func TestIssue3156_SearchFindsWorkByAValue(t *testing.T) {
	w := newWork3156(t)
	asks := map[string]map[string]any{
		"an object":        {"attributes": map[string]any{w.at("billing-code"): w.code}, "limit": 50},
		"a string of JSON": {"attributes": fmt.Sprintf(`{%q: {"op": "is", "value": %q}}`, w.at("billing-code"), strings.ToLower(w.code)), "limit": 50},
		"words":            {"intent": w.code, "limit": 50},
	}
	for name, args := range asks {
		args["purpose"] = purpose3156
		text := w.lead.callText2878("search", args)
		for what, id := range map[string]string{"the project": w.a, "the site": w.site, "the asset": w.asset, "the sub-project's application": w.app} {
			if !strings.Contains(text, id) {
				t.Errorf("%s does not find %s: %s", name, what, text)
			}
		}
		if !strings.Contains(text, "Billing code "+w.code+", through Acme website") {
			t.Errorf("%s: no hit says which attribute matched and through what: %s", name, text)
		}
		if name != "words" && strings.Contains(text, w.other) {
			t.Errorf("%s finds another project", name)
		}
		none := w.outsider.callText2878("search", args)
		for _, id := range []string{w.a, w.a1, w.site, w.asset, w.app, "through Acme"} {
			if strings.Contains(none, id) {
				t.Errorf("%s shows someone on no team %s", name, id)
			}
		}
	}
	for name, q := range map[string]string{"attr": "attr=" + url.QueryEscape(w.at("billing-code")+":is:"+w.code), "q": "q=" + url.QueryEscape(w.code)} {
		status, got := w.lead.rest(http.MethodGet, "/api/v1/portal/search?limit=50&"+q, nil)
		if text := text2892(got); status != http.StatusOK || !strings.Contains(text, "/portal/projects/"+w.a) || !strings.Contains(text, w.site) {
			t.Errorf("the portal's search by %s: %d %s", name, status, text)
		}
	}
}

// TestIssue3156_ListsFilterOnValues covers criteria 5 and 12: the Projects
// list and the Sites list keep what holds the value or is linked to a project
// that does, filters combine, and each test of an attribute answers.
func TestIssue3156_ListsFilterOnValues(t *testing.T) {
	w := newWork3156(t)
	listed := func(filter any) string {
		return text2892(w.lead.call("manage_project", map[string]any{"command": "list", "attributes": filter}))
	}
	date := w.at("initial-engagement-date")
	for name, filter := range map[string]any{
		"a value":           map[string]any{w.at("billing-code"): w.code},
		"a string of JSON":  fmt.Sprintf(`{%q: %q}`, w.at("billing-code"), w.code),
		"contains":          map[string]any{w.at("billing-code"): map[string]any{"op": "contains", "value": strings.ToLower(w.code[:8])}, date: map[string]any{"op": "after", "value": "2026-01-01"}},
		"between":           map[string]any{w.at("billing-code"): map[string]any{"op": "set"}, date: map[string]any{"op": "between", "from": "2026-02-01", "to": "2026-02-28"}},
		"a managers' value": map[string]any{w.at("rate"): "185.00 USD"},
	} {
		if text := listed(filter); !strings.Contains(text, w.a) || strings.Contains(text, w.other) {
			t.Errorf("%s: %s", name, text)
		}
	}
	for kind, want := range map[string]string{"project": w.a, "site": w.site} {
		status, got := w.lead.rest(http.MethodGet, "/api/v1/portal/attribute-matches?kind="+kind+"&attr="+url.QueryEscape(w.at("billing-code")+":is:"+w.code), nil)
		items, _ := got["items"].(map[string]any)
		if status != http.StatusOK || items[want] == nil || items[w.other] != nil {
			t.Errorf("the %s list: %d %v", kind, status, got)
		}
	}
	if text := refused2892(t, w.lead, map[string]any{"command": "list", "attributes": map[string]any{date: map[string]any{"op": "contains", "value": "2026"}}}); !strings.Contains(text, "Initial engagement date") {
		t.Errorf("a test the type does not take: %s", text)
	}
}

// TestIssue3156_FieldsOfAnEarlierReleaseAreCarriedOver covers criterion 6: a
// deployment on the release before, with a field of each kind and their values,
// starts on this one and shows them under Project details.
func TestIssue3156_FieldsOfAnEarlierReleaseAreCarriedOver(t *testing.T) {
	second := startSecond2412(t)
	project := project2892(t, second.admin, "Acme website", "")
	second.stop()
	downTo3156(t, second.platformDB(), 322)
	platformPSQL3156(t, second.platformDB(), `
		INSERT INTO project_fields (id, label, type, visibility, options, position, show_in_lists) VALUES
			('fld_code', 'Billing code', 'text', 'team', '[]', 0, true),
			('fld_phase', 'Phase', 'choice', 'team', '["Design", "Build"]', 1, false),
			('fld_margin', 'Margin', 'text', 'leads', '[]', 2, false);
		INSERT INTO project_field_values (project_id, field_id, value, updated_by) VALUES
			('`+project+`', 'fld_code', 'ACME-2041', 'dana@example.com'), ('`+project+`', 'fld_phase', 'Build', 'dana@example.com'),
			('`+project+`', 'fld_margin', '31 percent', 'dana@example.com');`)
	bin, err := issue2121Bin()
	if err != nil {
		t.Fatal(err)
	}
	second.startWith(t, bin, second.config3156(t))

	admin := connectAtFor(t, second.base, devAPIKey(), 5*time.Minute)
	got := values3156(groupOf3156(admin.call("manage_project", map[string]any{"command": "get", "project": project}), "project-details"))
	want := map[string][]string{"billing-code": {"ACME-2041"}, "phase": {"Build"}, "margin": {"31 percent"}}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("after the upgrade the project holds %v, want %v", got, want)
	}
	_, catalog := admin.rest(http.MethodGet, "/api/v1/admin/attribute-groups", nil)
	all, _ := catalog["groups"].([]any)
	groups := []any{}
	for _, g := range all {
		if group, _ := g.(map[string]any); group["builtin"] != true { // the project work groups of 000335
			groups = append(groups, g)
		}
	}
	if len(groups) != 1 {
		t.Fatalf("the groups after the upgrade: %v", catalog)
	}
	g, _ := groups[0].(map[string]any)
	if g["label"] != "Project details" || g["on_every_project"] != true {
		t.Errorf("the group: %v", g)
	}
	attributes, _ := g["attributes"].([]any)
	for i, want := range []map[string]any{
		{"label": "Billing code", "visibility": "readers", "show_in_lists": true, "type": "text"},
		{"label": "Phase", "visibility": "readers", "show_in_lists": false, "type": "choice"},
		{"label": "Margin", "visibility": "managers", "show_in_lists": false, "type": "text"},
	} {
		if i >= len(attributes) {
			t.Fatalf("the attributes: %v", attributes)
		}
		a, _ := attributes[i].(map[string]any)
		for k, v := range want {
			if a[k] != v {
				t.Errorf("attribute %d: %s = %v, want %v", i, k, a[k], v)
			}
		}
	}
}

// config3156 is the configuration the second deployment was started with.
func (s *second2412) config3156(t *testing.T) string {
	t.Helper()
	stamp := strings.TrimPrefix(s.platformDB(), "mcp_platform_2412_")
	path, err := filepath.Abs(filepath.Join("..", "..", "build", "2412", "platform-"+stamp+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// downTo3156 takes a deployment's database back to the schema of an earlier
// release, whose last migration is before.
func downTo3156(t *testing.T, db string, before int) {
	t.Helper()
	files, err := filepath.Glob("../../pkg/database/migrate/migrations/*.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	for _, f := range slices.Backward(files) {
		var n int
		if _, err := fmt.Sscanf(filepath.Base(f), "%06d", &n); err != nil {
			t.Fatal(err)
		}
		if n <= before {
			break
		}
		raw, err := os.ReadFile(f) // #nosec G304 -- a migration of this repository
		if err != nil {
			t.Fatal(err)
		}
		platformPSQL3156(t, db, string(raw))
	}
	platformPSQL3156(t, db, fmt.Sprintf("UPDATE schema_migrations SET version = %d, dirty = false", before))
}

func platformPSQL3156(t *testing.T, db, statements string) {
	t.Helper()
	conn, err := sql.Open("postgres", strings.Replace(issue1694DevDSN(), "/mcp_platform?", "/"+db+"?", 1))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // test
	if _, err := conn.ExecContext(t.Context(), statements); err != nil {
		t.Fatalf("on %s: %v", db, err)
	}
}
