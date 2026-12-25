//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3519: the options of an attribute become others with the save that
// changes them, and every definition is in the Change Log.
//
// Wire forms: PUT /api/v1/admin/attribute-groups/{group}/attributes/{attribute}
// takes a JSON object whose options and merge are arrays of objects.

func TestIssue3519_AMergeIsPartOfTheSaveAndInTheChangeLog(t *testing.T) {
	c := connect(t)
	group := defineGroup3156(t, c, "Acc 3519 "+unique1579(), []string{"project"}, map[string]any{
		"label": "Tier", "type": "choice", "visibility": "readers",
		"options": []any{map[string]any{"label": "Standard", "aliases": []any{}}, map[string]any{"label": "Normal", "aliases": []any{}}},
	})
	key := ""
	for _, g := range rows(t, c.got("/api/v1/admin/attribute-groups"), "groups") {
		if g["key"] == group {
			key = asString(rows(t, g, "attributes")[0]["key"])
		}
	}
	options := optionsNow3156(t, c, group, key)
	from, into := asString(asMap(options[1])["key"]), asString(asMap(options[0])["key"])
	status, out := c.rest(http.MethodPut, "/api/v1/admin/attribute-groups/"+group+"/attributes/"+key, jsonBody(t, map[string]any{
		"label": "Tier", "type": "choice", "visibility": "readers", "options": options[:1],
		"merge": []any{map[string]any{"from": from, "into": into}},
	}))
	if status != http.StatusOK {
		t.Fatalf("saving with a merge: %d %v", status, out)
	}
	if left := optionsNow3156(t, c, group, key); len(left) != 1 {
		t.Errorf("the merged option is still there: %v", left)
	}
	if log := logged3563(t, c, "setting", "attribute_group/"+group); len(log) == 0 {
		t.Error("the Change Log does not have the attribute")
	}
	if asMap(section3502(c, "attributes")["versions"])[group] == nil {
		t.Error("the group has no version to save with")
	}
}
