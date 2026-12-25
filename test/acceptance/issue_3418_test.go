//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3418: versions, and going back to one.
//
// Wire forms: query strings, and a JSON object of a string and a boolean. No
// parameter admits a second form.

// TestIssue3418_GoingBackSavesTheOlderCodeAsNew, and no version is lost.
func TestIssue3418_GoingBackSavesTheOlderCodeAsNew(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, name := c.automation("acc3418", regionReport, nil, nil)
	c.saveEdit(map[string]any{"command": "update", "name": name, "source": strings.Replace(regionReport, "\"region\": region", "\"area\": region", 1)}, nil)
	path := automationsAPI + "/" + id + "/versions/"
	list := rows(t, c.got(path+"list"), "items")
	if len(list) != 2 || list[0]["version"] != float64(2) || list[0]["lines_added"] == nil || list[0]["source"] != nil {
		t.Fatalf("the versions are %v", list)
	}
	first := c.got(path + "1?with=2")
	if under(first, "with", "version") != float64(2) || !strings.Contains(fmt.Sprint(first["source"]), "\"region\": region") {
		t.Errorf("version 1 reads %v", first)
	}
	status, out := c.based(http.MethodPost, path+"1/restore", "1", map[string]any{"change_summary": "Version 1 again.", "user_agreed": true})
	if status != http.StatusConflict {
		t.Errorf("going back from an old page: %d %v", status, out)
	}
	c.does(http.StatusOK, http.MethodPost, path+"1/restore", "2", map[string]any{"change_summary": "Version 1 again.", "user_agreed": true})
	if now := c.got(path + "list"); now["total"] != float64(3) {
		t.Errorf("there are %v versions, want 3", now["total"])
	}
	if now := c.got(automationsAPI + "/" + id); now["source"] != first["source"] {
		t.Error("the code is not that of version 1")
	}
}
