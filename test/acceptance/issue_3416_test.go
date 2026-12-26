//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3416: the runs of one automation.
//
// Wire forms: query strings. No
// parameter admits a second form.

// TestIssue3416_TheRunsOfOneAutomation in pages, with how many worked and failed
// of all that match.
func TestIssue3416_TheRunsOfOneAutomation(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, name := c.automation("acc3416", regionReport, nil, nil)
	for range 3 {
		c.ran(name, "succeeded", nil)
	}
	out := c.got(automationsAPI + "/" + id + "/runs/list?per_page=2&f.result=done")
	if len(rows(t, out, "items")) != 2 || out["total"] != float64(3) {
		t.Errorf("the first page reads %v", out)
	}
	if under(out, "figures", "worked") != float64(3) || under(out, "figures", "failed") != float64(0) {
		t.Errorf("the numbers are %v", out["figures"])
	}
	if out := c.got(automationsAPI + "/" + id + "/runs/list?f.result=failed"); out["total"] != float64(0) || out["all"] != float64(3) {
		t.Errorf("none failed, and the list says %v", out)
	}
}
