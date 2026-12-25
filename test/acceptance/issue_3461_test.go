//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3461: the Connections list says of every connection what it
// is, whether it works and why not, and can be searched and sorted.
//
// Wire forms: the list takes a query of strings; saving a connection takes a
// JSON object. No parameter admits a second form.

func TestIssue3461_TheListSaysWhatEachConnectionIs(t *testing.T) {
	c := connect(t)
	name := c.connected("api", "acc3461-api", fixtureConnectionConfig("acc3461", ""))
	list := c.got(adminInstances + "list?q=" + name)
	item := itemNamed(rows(t, list, "items"), name)
	if item == nil || item["kind"] != "api" || item["set_in"] != "portal" || item["can_change"] != true || item["address"] != "localhost:9282" {
		t.Fatalf("the saved connection reads %v", item)
	}
	for _, key := range []string{"state", "problems", "projects", "tools", "version", "waiting_for", "needs_attention"} {
		if _, ok := item[key]; !ok {
			t.Errorf("the item has no %s", key)
		}
	}
	file := itemNamed(rows(t, c.got(adminInstances+"list?q=dev-s3&f.kind=s3"), "items"), "dev-s3")
	if file == nil || file["set_in"] != "file" || file["can_change"] != false {
		t.Errorf("a connection of the configuration file reads %v", file)
	}
	if first := rows(t, c.got(adminInstances+"list?q=dev-s3"), "items")[0]; first["name"] != "dev-s3" {
		t.Errorf("the best match is not first: %v", first["name"])
	}
	for _, sort := range []string{"state", "kind", "name", "tools", "changed", "-name"} {
		c.got(adminInstances + "list?sort=" + sort)
	}
	if status, _ := c.rest(http.MethodGet, adminInstances+"list?sort=credential", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("an unknown order answers %d", status)
	}
	if found := asJSONString(t, list); len(found) == 0 || containsAny(found, issue1592FixtureKey) {
		t.Error("the list holds the key")
	}
	onlyAdministrators(t, adminInstances+"list")
}

func TestIssue3461_ManyConnectionsAreTestedAtOnce(t *testing.T) {
	c := connect(t)
	status, out := c.rest(http.MethodPost, adminInstances+"bulk", jsonBody(t, map[string]any{"action": "test", "ids": []string{"s3/dev-s3", "s3/acc3461-none"}}))
	if status != http.StatusOK {
		t.Fatalf("testing two connections: %d %v", status, out)
	}
	contains(t, "the answer", out, "s3/dev-s3", "s3/acc3461-none")
	waitFor(t, "the test in the list", func() (bool, string) {
		item := itemNamed(rows(t, c.got(adminInstances+"list?q=dev-s3"), "items"), "dev-s3")
		return item["last_test"] != nil, asJSONString(t, item)
	})
}
