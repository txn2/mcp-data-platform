//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3097: an administrator's list of project fields counts the
// projects holding a value for each, so Settings shows it and the delete
// confirmation says what deleting a field removes.
//
// Wire forms: PUT /api/v1/admin/project-fields takes a JSON object of label,
// type and visibility strings; a project's value is set both by PATCH
// /api/v1/portal/projects/{id} with fields as a JSON object of strings and by
// manage_project with fields as a JSON object of strings (its schema admits
// only that form), sent as literal tools/call params, and cleared by PATCH
// with an empty string; GET /api/v1/portal/project-fields takes no parameters.

// field3097 defines a text field and deletes it at the end.
func field3097(t *testing.T, admin *client, label string) string {
	t.Helper()
	status, field := admin.rest(http.MethodPut, "/api/v1/admin/project-fields", jsonBody(t, map[string]any{
		"label": label + " " + unique1579(), "type": "text", "visibility": "team",
	}))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("defining %s: %d %v", label, status, field)
	}
	fid, _ := field["id"].(string)
	t.Cleanup(func() { _, _ = admin.rest(http.MethodDelete, "/api/v1/admin/project-fields/"+fid, http.NoBody) })
	return fid
}

// uses3097 is each field's uses as c's list carries it, by id: nil when the
// list carries none for the field.
func uses3097(t *testing.T, c *client) map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/project-fields", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("listing project fields: %d %v", status, out)
	}
	list, _ := out["fields"].([]any)
	got := map[string]any{}
	for _, raw := range list {
		f, _ := raw.(map[string]any)
		id, _ := f["id"].(string)
		got[id] = f["uses"]
	}
	return got
}

// TestIssue3097_AnAdministratorSeesHowManyProjectsHoldAField covers the first,
// third and fourth sentences: with a field set on 12 projects an
// administrator's list says uses 12, a non-administrator's carries no uses,
// and after one project clears its value the list says 11.
func TestIssue3097_AnAdministratorSeesHowManyProjectsHoldAField(t *testing.T) {
	admin := connect(t)
	region := field3097(t, admin, "Region")
	var first string
	for i := range 12 {
		id := project2892(t, admin, "Region", "")
		if i%2 == 0 {
			if status, out := admin.rest(http.MethodPatch, "/api/v1/portal/projects/"+id, jsonBody(t, map[string]any{"fields": map[string]any{region: "East"}})); status != http.StatusOK {
				t.Fatalf("setting Region on %s: %d %v", id, status, out)
			}
		} else {
			admin.call("manage_project", map[string]any{"command": "update", "project": id, "fields": map[string]any{region: "West"}})
		}
		if first == "" {
			first = id
		}
	}
	if got := uses3097(t, admin)[region]; got != float64(12) {
		t.Fatalf("an administrator's list says uses %v, want 12", got)
	}

	analyst := connectAs(t, devAnalystKey)
	for id, uses := range uses3097(t, analyst) {
		if uses != nil {
			t.Fatalf("a non-administrator's list carries uses %v for %s", uses, id)
		}
	}

	if status, out := admin.rest(http.MethodPatch, "/api/v1/portal/projects/"+first, jsonBody(t, map[string]any{"fields": map[string]any{region: ""}})); status != http.StatusOK {
		t.Fatalf("clearing Region on %s: %d %v", first, status, out)
	}
	if got := uses3097(t, admin)[region]; got != float64(11) {
		t.Fatalf("after one project cleared its value the list says uses %v, want 11", got)
	}
}

// TestIssue3097_AnUnusedFieldSaysZeroAndIsDeleted covers the second sentence:
// a field no project holds says uses 0, and deleting it removes it.
func TestIssue3097_AnUnusedFieldSaysZeroAndIsDeleted(t *testing.T) {
	admin := connect(t)
	launch := field3097(t, admin, "Launch date")
	uses, listed := uses3097(t, admin)[launch]
	if !listed || uses != float64(0) {
		t.Fatalf("an unused field says uses %v (listed %v), want 0", uses, listed)
	}
	if status, out := admin.rest(http.MethodDelete, "/api/v1/admin/project-fields/"+launch, http.NoBody); status != http.StatusNoContent {
		t.Fatalf("deleting the unused field: %d %v", status, out)
	}
	if _, still := uses3097(t, admin)[launch]; still {
		t.Fatal("the deleted field is still listed")
	}
}
