//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3432: one scratch table: update it, change what it shows, remove it.
//
// Wire forms: columns is an array of objects of strings, follows a boolean. No
// parameter admits a second form.

// TestIssue3432_ATableIsUpdatedFromItsPage and keeps its id.
func TestIssue3432_ATableIsUpdatedFromItsPage(t *testing.T) {
	c := connect(t)
	reference, id := tableMade(t, c, "3432")
	path := tablesAPI + "/" + id
	if first := c.got(path + "/rows"); first["total"] != float64(2) {
		t.Fatalf("the first rows: %v", first)
	}
	replace1577(t, c, reference, map[string]any{"content": "store_id,units\n1,10\n2,20\n3,30\n"})
	updated := c.does(http.StatusOK, http.MethodPost, path+"/update", asString(c.got(path + "/detail")["base_version"]), map[string]any{})
	if updated["id"] != id || updated["version"] != float64(2) {
		t.Fatalf("after the update: %v", updated)
	}
	if now := c.got(path + "/rows"); now["total"] != float64(3) {
		t.Errorf("after the update the table has %v rows, want 3", now["total"])
	}
}

// TestIssue3432_ColumnsThatDoNotFitChangeNothing, and the refusal says where.
func TestIssue3432_ColumnsThatDoNotFitChangeNothing(t *testing.T) {
	c, peer := connect(t), connectAs(t, devPeerAPIKey)
	_, id := tableMade(t, c, "3432c")
	path := tablesAPI + "/" + id
	columns := func(second string) map[string]any {
		return map[string]any{"columns": []any{map[string]any{"name": "store", "type": "BIGINT"}, map[string]any{"name": "units", "type": second}}}
	}
	refused := c.does(http.StatusConflict, http.MethodPatch, path, "", columns("DATE"))
	if refused["line"] == nil || refused["column"] != "units" {
		t.Errorf("the refusal: %v", refused)
	}
	before := c.got(path + "/detail")
	if asJSON(before["declared_columns"]) == asJSON(columns("DATE")["columns"]) {
		t.Fatalf("the refused columns are in use: %v", before["declared_columns"])
	}
	if status, out := peer.based(http.MethodPatch, path, "", columns("BIGINT")); status != http.StatusForbidden && status != http.StatusNotFound {
		t.Errorf("somebody else changes the table: %d %v", status, out)
	}
	changed := c.does(http.StatusOK, http.MethodPatch, path, asString(before["base_version"]), columns("BIGINT"))
	if changed["base_version"] == before["base_version"] {
		t.Errorf("the change left the version: %v", changed)
	}
	// Types make a converted copy of the file, and the table has its old columns
	// until that is ready.
	waitFor(t, "the new columns", func() (bool, string) {
		now := c.got(path + "/detail")
		return now["own_columns"] == true && asJSON(now["declared_columns"]) == asJSON(columns("BIGINT")["columns"]), asJSON(now)
	})
}

// TestIssue3432_ARemovedTableIsGone, for its address and for the list.
func TestIssue3432_ARemovedTableIsGone(t *testing.T) {
	c := connect(t)
	_, id := tableMade(t, c, "3432r")
	path := tablesAPI + "/" + id
	if out := c.does(http.StatusOK, http.MethodDelete, path, asString(c.got(path + "/detail")["base_version"]), nil); out["id"] != id || out["left"] != false {
		t.Errorf("removing it: %v", out)
	}
	if status, _ := c.rest(http.MethodGet, path+"/detail", http.NoBody); status != http.StatusNotFound {
		t.Errorf("the removed table answers %d", status)
	}
}
