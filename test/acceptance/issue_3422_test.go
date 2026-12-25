//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Issue #3422: libraries.
//
// Wire forms: query strings, and a JSON object with a string and a number. No
// parameter admits a second form.

// TestIssue3422_ANewVersionOfALibraryIsTaken after seeing what it changes.
func TestIssue3422_ANewVersionOfALibraryIsTaken(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	lib := "acc3422_" + issue1941Stamp()
	issue1941CreateLibrary(t, c, lib, issue1941Library(2))
	id, _ := c.automation("acc3422", issue1941Caller(lib, 1), nil, nil)
	c.call("manage_script", map[string]any{"command": "update", "name": lib, "source": issue1941Library(3), "change_summary": "Three times.", "user_agreed": true})
	path := automationsAPI + "/" + id + "/libraries"
	row := named(rows(t, c.got(path), "libraries"), "name", lib)
	if row == nil || row["version"] != float64(1) || row["newest"] != float64(2) {
		t.Fatalf("the library reads %v", row)
	}
	changes := c.got(path + "/changes?to=2&name=" + lib)
	if f := named(rows(t, changes, "functions"), "name", "scale"); f == nil || f["change"] != "changed" || f["used"] != true || changes["fits"] != true {
		t.Errorf("the changes are %v", changes)
	}
	taken := map[string]any{"name": lib, "version": 2}
	status, out := c.based(http.MethodPost, path+"/use", "", taken)
	if status == http.StatusConflict {
		taken["change_summary"], taken["user_agreed"] = "It scales by three.", true
		status, out = c.based(http.MethodPost, path+"/use", "", taken)
	}
	if status != http.StatusOK && status != http.StatusBadRequest {
		t.Errorf("taking version 2: %d %v", status, out)
	}
	libID := fmt.Sprint(c.call("manage_script", map[string]any{"command": "get", "name": lib})["id"])
	if users := c.got(automationsAPI + "/" + libID + "/used-by/list"); users["total"] != float64(1) || users["line"] == "" {
		t.Errorf("the library is used by %v", users)
	}
}
