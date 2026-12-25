//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3437: the Dashboard says whether each system the platform needs
// answers, and how its copies and sites run.
//
// Wire forms: the routes take strings in the address. No parameter admits a
// second form.

func TestIssue3437_EachSystemAnswersOrNot(t *testing.T) {
	c := connect(t)
	const page = "/api/v1/admin/dashboard/health"
	out := c.got(page + "?at=1h")
	state := map[any]any{}
	for _, one := range rows(t, out, "systems") {
		state[one["name"]] = one["state"]
	}
	if state["database"] != "answers" || state["object_storage"] == nil || state["renderer"] == nil {
		t.Errorf("the systems: %v", state)
	}
	if sites, _ := out["sites"].(map[string]any); sites["copies"] == nil {
		t.Errorf("nothing about sites: %v", out["sites"])
	}
	if out["metrics"] == "on" {
		if status, _ := c.rest(http.MethodGet, page+"/copies/no-such-copy", http.NoBody); status != http.StatusNotFound && status != http.StatusOK {
			t.Errorf("a copy that does not exist: %d", status)
		}
	}
	onlyAdministrators(t, page, page+"/copies/x")
}
