//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3097, over the attributes that replaced project fields
// (#3156): an administrator's list counts the items holding a value for each,
// so Settings > Attributes shows how much each is used.
//
// Wire forms: POST /api/v1/admin/attribute-groups and its attributes take JSON
// objects; a project's value is set both by PATCH
// /api/v1/portal/item-attributes with a JSON object and by manage_project with
// attributes as a JSON object, sent as literal tools/call params, and cleared
// by null and by an empty string; the lists take no parameters.

// uses3097 is each attribute's uses as the list at path carries it, for one
// group: nil when it carries none.
func uses3097(t *testing.T, c *client, path, group string) map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, path, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("listing attribute groups: %d %v", status, out)
	}
	list, _ := out["groups"].([]any)
	got := map[string]any{}
	for _, raw := range list {
		g, _ := raw.(map[string]any)
		if g["key"] != group {
			continue
		}
		attributes, _ := g["attributes"].([]any)
		for _, rawAttribute := range attributes {
			a, _ := rawAttribute.(map[string]any)
			got[asString(a["key"])] = a["uses"]
		}
	}
	if len(got) == 0 {
		t.Fatalf("%s does not list the group %s", path, group)
	}
	return got
}

// TestIssue3097_AnAdministratorSeesHowManyProjectsHoldAnAttribute: with a
// value on 12 projects an administrator's list says uses 12 and 0 for one no
// project holds, a non-administrator's carries no uses, and after two projects
// clear their value the list says 10.
func TestIssue3097_AnAdministratorSeesHowManyProjectsHoldAnAttribute(t *testing.T) {
	admin := connect(t)
	group := defineGroup3156(t, admin, "Region "+unique1579(), []string{"project"},
		map[string]any{"label": "Region", "type": "text"}, map[string]any{"label": "Launch date", "type": "date"})
	inPortal := func(project string, value any) {
		t.Helper()
		body := map[string]any{"attributes": map[string]any{group: map[string]any{"region": value}}}
		if status, out := admin.rest(http.MethodPatch, "/api/v1/portal/item-attributes?kind=project&id="+project, jsonBody(t, body)); status != http.StatusOK {
			t.Fatalf("setting Region on %s: %d %v", project, status, out)
		}
	}
	projects := make([]string, 12)
	for i := range projects {
		projects[i] = project2892(t, admin, "Region", "")
		admin.call("manage_project", map[string]any{"command": "update", "project": projects[i], "add_group": group})
		if i%2 == 0 {
			inPortal(projects[i], "East")
		} else {
			admin.call("manage_project", map[string]any{"command": "update", "project": projects[i], "attributes": map[string]any{group: map[string]any{"region": "West"}}})
		}
	}
	const catalog = "/api/v1/admin/attribute-groups"
	if got := uses3097(t, admin, catalog, group); got["region"] != float64(12) || got["launch-date"] != float64(0) {
		t.Fatalf("an administrator's list says %v, want 12 and 0", got)
	}
	for key, uses := range uses3097(t, connectAs(t, devAnalystKey), "/api/v1/portal/attribute-groups", group) {
		if uses != nil {
			t.Fatalf("a non-administrator's list carries uses %v for %s", uses, key)
		}
	}
	inPortal(projects[0], nil)
	inPortal(projects[2], "")
	if got := uses3097(t, admin, catalog, group)["region"]; got != float64(10) {
		t.Fatalf("after two projects cleared their value the list says uses %v, want 10", got)
	}
}
