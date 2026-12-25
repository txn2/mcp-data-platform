//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Issue #3420: state and files.
//
// Wire forms: the state is a JSON object. No
// parameter admits a second form.

// TestIssue3420_TheStateBeforeAChangeByHandIsKept, and an edit made on an old
// one is refused.
func TestIssue3420_TheStateBeforeAChangeByHandIsKept(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, _ := c.automation("acc3420", regionReport, nil, nil)
	path := automationsAPI + "/" + id + "/state"
	first := c.does(http.StatusOK, http.MethodPut, path, "", map[string]any{"state": map[string]any{"last_order": 100482}})
	version := fmt.Sprint(first["revision"])
	second := c.does(http.StatusOK, http.MethodPut, path, version, map[string]any{"state": map[string]any{"last_order": 0}})
	if under(second, "replaced", "state", "last_order") != float64(100482) {
		t.Errorf("the state before is not kept: %v", second)
	}
	c.does(http.StatusConflict, http.MethodPut, path, version, map[string]any{"state": map[string]any{"last_order": 7}})
	if files := c.got(automationsAPI + "/" + id + "/files/list"); files["all"] != float64(0) {
		t.Errorf("an automation that wrote nothing has files: %v", files)
	}
	for _, p := range []string{path, automationsAPI + "/" + id + "/files/list"} {
		if status, _ := connectAs(t, devPeerAPIKey).rest(http.MethodGet, p, http.NoBody); status == http.StatusOK {
			t.Errorf("another member reads %s", p)
		}
	}
}
