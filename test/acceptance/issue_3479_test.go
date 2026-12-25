//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"testing"
)

// Acceptance for #3479: the list of personas says who has each, what it can use and
// where it is set, and finds one by what it does.
//
// Wire forms: GET /api/v1/admin/personas/list (q, f.*, sort, page) takes query strings;
// POST .../personas/new takes a JSON object with roles as an array of strings.

const personas3479 = "/api/v1/admin/personas"

// persona3479 makes a persona given by one role, and deletes it afterwards.
func persona3479(t *testing.T, admin *client, role string) string {
	t.Helper()
	name := endpointName("acc-persona")
	status, out := admin.based(http.MethodPost, personas3479+"/new", "", map[string]any{
		"name": name, "display_name": "Persona " + name, "description": "Made by an acceptance test", "for": "internal", "roles": []string{role},
	})
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("making a persona: %d %v", status, out)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, personas3479+"/"+name, http.NoBody) })
	return name
}

func undo3479(admin *client, out map[string]any) (int, map[string]any) {
	return admin.rest(http.MethodPost, "/api/v1/portal/undo/"+asString(asMap(out["undo"])["id"]), http.NoBody)
}

func TestIssue3479_TheListFindsAPersonaByWhatItIs(t *testing.T) {
	admin := connect(t)
	role := endpointName("acc-role")
	name := persona3479(t, admin, role)
	for _, query := range []string{"?q=" + name, "?q=" + role, "?f.role=" + role} {
		found := rows(t, admin.got(personas3479+"/list"+query), "personas")
		if len(found) != 1 || found[0]["name"] != name {
			t.Errorf("%s: %s", query, asJSON(found))
			continue
		}
		if row := found[0]; row["set_in"] != "portal" || asString(row["version"]) == "" || row["use"] == nil || number2588(row["people"]) != 0 {
			t.Errorf("the row: %s", asJSON(row))
		}
	}
	all := rows(t, admin.got(personas3479+"/list?sort=name&per_page=200"), "personas")
	if !slices.ContainsFunc(all, func(p map[string]any) bool { return p["administrator"] == true && asString(p["not_deletable"]) != "" }) {
		t.Errorf("no persona is the administrators', which cannot be deleted: %s", asJSON(all))
	}
	if status, _ := admin.rest(http.MethodGet, personas3479+"/list?f.color=red", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a filter there is not: %d", status)
	}
	onlyAdministrators(t, personas3479+"/list", personas3479+"/roles", personas3479+"/name-available?name=x")
}
