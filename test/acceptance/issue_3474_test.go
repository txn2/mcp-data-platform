//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3474: an application database is tried, and the editor says
// how many servers open connections to it.
//
// Wire forms: check takes one JSON object. No parameter admits a second form.

func TestIssue3474_AnApplicationDatabase(t *testing.T) {
	c := connect(t)
	free := "acc3474-" + unique1579()
	stateIs(t, "the dev stack's order system", c.tried("appdb", free, appdbConfig()), "works")
	wrong := c.tried("appdb", free, with(appdbConfig(), map[string]any{"password": "not-this-one-3474"}))
	stateIs(t, "a wrong password", wrong, "refused")
	if containsAny(asJSONString(t, wrong), "not-this-one-3474") {
		t.Error("the answer holds the password")
	}
	recorded(t, "connection_check", free, "not-this-one-3474")
	c.notStored("appdb", free)
	if servers, _ := c.got(adminInstances + "editor")["servers"].(float64); int(servers) != len(replicas(t)) {
		t.Errorf("the editor says %v servers, and %d run", servers, len(replicas(t)))
	}
}
