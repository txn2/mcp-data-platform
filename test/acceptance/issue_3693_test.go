//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3693: a capture's screen is one argument, size, which takes a
// name or a width and height; each argument and command that went is refused by
// name with what replaces it, and no tool, page or schema still offers it. A
// collection is filled with set_sections and shared in the portal. That a page
// being captured writes nothing on dev is issue_3113_test.go, and that a branch
// takes a file from its original in the portal is issue_3083_test.go.
//
// Threat model: allow_writes was the one way a capture could change stored
// data; the refusal holds for every address the page writes to
// (issue_3113_test.go).
//
// Wire forms: size is a string in both its forms, a name and "1100x800"; sizes
// a list of strings mixing both; the removed arguments are sent as the type
// each had: integers, strings, booleans and lists.

// TestIssue3693_AScreenIsANameOrPixels on both tools, and one outside the limits
// is refused with them.
func TestIssue3693_AScreenIsANameOrPixels(t *testing.T) {
	c := connectAs(t, keyOwner2604)
	id := save2980(t, c, "acc-3693", "<h1>A screen</h1>")
	s := site2949(t, keyOwner2604)
	got, refusal := capture2980(t, c, map[string]any{"asset_id": id, "size": "1100x800"})
	if refusal != "" || len(got.pics) != 1 || got.pics[0].Bounds().Dx() != 1100 || got.pics[0].Bounds().Dy() != 800 {
		t.Errorf("manage_asset size 1100x800: %q %v", refusal, got.out)
	}
	page, refusal := capture2949(t, c, map[string]any{"site": s.name, "size": "1100x800"})
	if refusal != "" || page.img.Bounds().Dx() != 1100 || page.img.Bounds().Dy() != 800 {
		t.Errorf("manage_site size 1100x800: %q %v", refusal, page.out)
	}
	mixed, refusal := captureWith2980(t, c, "manage_site", map[string]any{"command": "capture", "site": s.name, "sizes": []string{"phone", "1100x800"}})
	if refusal != "" || len(mixed.pics) != 2 {
		t.Fatalf("sizes: %q, %d pictures", refusal, len(mixed.pics))
	}
	if a, b := mixed.pics[0].Bounds().Dx(), mixed.pics[1].Bounds().Dx(); a != 390 || b != 1100 {
		t.Errorf("sizes draws pages %d and %d px wide, want 390 and 1100", a, b)
	}
	for _, size := range []string{"100x800", "2561x800", "1100x479", "1100x2001"} {
		for tool, args := range map[string]map[string]any{
			"manage_asset": {"action": "capture", "asset_id": id, "size": size},
			"manage_site":  {"command": "capture", "site": s.name, "size": size},
		} {
			said := refused2539(t, c, tool, args)
			for _, limit := range []string{"320", "2560", "480", "2000"} {
				if !strings.Contains(said, limit) {
					t.Errorf("%s size %s is refused without the limit %s: %s", tool, size, limit, said)
				}
			}
		}
	}
}

// removed3693 is each argument that went, with a value of the type it had.
var removed3693 = map[string]map[string]any{
	"manage_asset": {
		"section_title": "Notes", "recipients": []string{"ann@example.com"}, "width": 1100, "height": 800, "color_scheme": "dark", "keep_scroll": true,
	},
	"manage_site": {
		"width": 1100, "height": 800, "color_scheme": "dark", "keep_scroll": true, "pictures": []string{"/"}, "allow_writes": true,
		"all_unchanged": true, "replace": true,
	},
}

// TestIssue3693_WhatWentIsRefusedByName, and is in no schema.
func TestIssue3693_WhatWentIsRefusedByName(t *testing.T) {
	c := connect(t)
	base := map[string]map[string]any{
		"manage_asset": {"action": "capture", "asset_id": "none"},
		"manage_site":  {"command": "capture", "site": site2588(t, c).name},
	}
	for tool, args := range removed3693 {
		for name, value := range args {
			call := map[string]any{name: value}
			for k, v := range base[tool] {
				call[k] = v
			}
			if said := refused2539(t, c, tool, call); !strings.Contains(said, name) || !strings.Contains(said, "no longer") {
				t.Errorf("%s %s is refused without its name and what replaces it: %s", tool, name, said)
			}
		}
	}
	for _, call := range []struct {
		tool, want string
		args       map[string]any
	}{
		{"manage_asset", "set_sections", map[string]any{"action": "add_to_collection", "collection_id": "x"}},
		{"manage_asset", "set_sections", map[string]any{"action": "remove_from_collection", "collection_id": "x"}},
		{"manage_asset", "portal", map[string]any{"action": "share", "collection_id": "x"}},
		{"manage_asset", "portal", map[string]any{"action": "list_shares", "collection_id": "x"}},
		{"manage_asset", "portal", map[string]any{"action": "revoke_share", "collection_id": "x"}},
		{"manage_site", "Release tab", map[string]any{"command": "branch_copy", "site": "x"}},
		{"manage_site", "one page", map[string]any{"command": "capture", "site": "x", "paths": []string{"/", "/about"}}},
	} {
		if said := refused2539(t, c, call.tool, call.args); !strings.Contains(said, call.want) {
			t.Errorf("%s %v is refused without %q: %s", call.tool, call.args, call.want, said)
		}
	}
	for _, tool := range c.tools() {
		args, ok := removed3693[tool.Name]
		if !ok {
			continue
		}
		schema := asMap(asMap(tool.InputSchema)["properties"])
		if len(schema) == 0 {
			t.Fatalf("%s lists no arguments", tool.Name)
		}
		for name := range args {
			if _, there := schema[name]; there {
				t.Errorf("%s still takes %s", tool.Name, name)
			}
		}
		text := tool.Description + asJSON(tool.InputSchema)
		for _, gone := range []string{"add_to_collection", "remove_from_collection", "branch_copy", "allow_writes", "keep_scroll", "color_scheme"} {
			if strings.Contains(text, gone) {
				t.Errorf("%s still names %s", tool.Name, gone)
			}
		}
		t.Logf("%s: schema %d bytes, description %d", tool.Name, len(asJSON(tool.InputSchema)), len(tool.Description))
	}
	rows, err := devDB(t).QueryContext(t.Context(), `SELECT slug FROM portal_knowledge_pages WHERE builtin AND deleted_at IS NULL
		AND body ~ 'add_to_collection|remove_from_collection|branch_copy|keep_scroll|all_unchanged|section_title|capture[^.]*allow_writes'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck // read to its end
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			t.Fatal(err)
		}
		t.Errorf("%s still teaches a call that went", slug)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// TestIssue3693_ACollectionIsFilledByOneCallAndSharedInThePortal: set_sections
// writes the sections with an asset in each, and a person shares the collection
// on its page and ends the share there.
func TestIssue3693_ACollectionIsFilledByOneCallAndSharedInThePortal(t *testing.T) {
	c := connect(t)
	one, _ := saveReport(t, c, "3693")
	two, _ := saveReport(t, c, "3693")
	coll := collection1832(t, c, "acc-3693-"+unique1579(), nil)
	c.call("manage_asset", map[string]any{"action": "set_sections", "collection_id": coll, "sections": []map[string]any{
		{"title": "First", "items": []map[string]any{{"asset_id": one}}},
		{"title": "Second", "items": []map[string]any{{"asset_id": two}}},
	}})
	if got := asJSON(c.call("manage_asset", map[string]any{"action": "get_collection", "collection_id": coll})); !strings.Contains(got, one) || !strings.Contains(got, two) {
		t.Errorf("the collection does not hold both assets: %.500s", got)
	}
	status, share := c.rest(http.MethodPost, "/api/v1/portal/collections/"+coll+"/shares", jsonBody(t, map[string]any{"shared_with_email": emailDirector2559, "permission": "viewer"}))
	if status >= http.StatusBadRequest {
		t.Fatalf("sharing the collection in the portal answered %d: %v", status, share)
	}
	id := asString(asMap(share["share"])["id"])
	if status, out := c.rest(http.MethodDelete, "/api/v1/portal/shares/"+id, http.NoBody); id == "" || status >= http.StatusBadRequest {
		t.Errorf("ending the share %q in the portal answered %d: %v", id, status, out)
	}
}
