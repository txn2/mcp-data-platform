//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Issue #3405: the header of an automation.
//
// Wire forms: a JSON object with one or both names as strings. No
// parameter admits a second form.

// TestIssue3405_BothNamesChangeTogether, or neither, and never over somebody
// else's change.
func TestIssue3405_BothNamesChangeTogether(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, name := c.automation("acc3405", regionReport, nil, nil)
	_, taken := c.automation("acc3405", regionReport, nil, nil)
	version := fmt.Sprint(c.listed(id, "")["version"])
	out := c.does(http.StatusUnprocessableEntity, http.MethodPut, automationsAPI+"/"+id+"/names", version, map[string]any{"display_name": "Changed", "name": taken})
	if row := c.listed(id, ""); row["display_name"] == "Changed" || row["name"] != name {
		t.Errorf("a refused name (%v) changed %v", out["detail"], row)
	}
	next := name + "x"
	out = c.does(http.StatusOK, http.MethodPut, automationsAPI+"/"+id+"/names", version, map[string]any{"display_name": "Sales by region " + next, "name": next})
	t.Cleanup(func() { c.rest(http.MethodDelete, automationsAPI+"/"+id, http.NoBody) })
	if out["name"] != next || out["version"] == nil {
		t.Errorf("the answer is %v", out)
	}
	c.does(http.StatusConflict, http.MethodPut, automationsAPI+"/"+id+"/names", version, map[string]any{"display_name": "From an old page"})
}

// TestIssue3405_WhatTheHeaderSays: how often it failed in a row, for everyone,
// and its files for the owner alone.
func TestIssue3405_WhatTheHeaderSays(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, name := c.automation("acc3405", "def main():\n    \"\"\"Fails on its input.\"\"\"\n    fail(\"no rows\")\n", nil, nil)
	c.ran(name, "failed", nil)
	c.ran(name, "failed", nil)
	if out := c.got(automationsAPI + "/" + id + "/overview"); out["failed_in_row"] != float64(2) || out["owner_known"] == nil {
		t.Errorf("the owner reads %v", out)
	}
	if out := connectAs(t, devPeerAPIKey).got(automationsAPI + "/" + id + "/overview"); out["failed_in_row"] != float64(2) || out["files"] != nil || out["owner_known"] != nil {
		t.Errorf("another member reads %v", out)
	}
	c.does(http.StatusOK, http.MethodPost, automationsAPI+"/"+id+"/disable", "", nil)
	if row := c.listed(id, ""); row["state"] != "off" {
		t.Errorf("turned off, it reads %v", row["state"])
	}
}
