//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3462: a connection's own page says its state, what uses it
// and what happened to its sign-in, and removes settings nothing reads.
//
// Wire forms: every route takes a path and a query of strings; saving a
// connection takes a JSON object. No parameter admits a second form.

func TestIssue3462_AConnectionsPage(t *testing.T) {
	c := connect(t)
	name := c.connected("api", "acc3462", with(fixtureConnectionConfig("acc3462", ""), map[string]any{"old_timeout": "5"}))
	path := adminInstances + "api/" + name
	page := c.got(path + "/state?q=" + name)
	if unused := listIn(page["unused"]); len(unused) != 1 || unused[0] != "old_timeout" {
		t.Errorf("the setting nothing reads: %v", page["unused"])
	}
	if place := asMap(page["place"]); place["position"] != float64(1) || place["total"] != float64(1) {
		t.Errorf("place: %v", place)
	}
	if status, out := c.rest(http.MethodPost, path+"/remove-unused", http.NoBody); status != http.StatusOK {
		t.Fatalf("removing it: %d %v", status, out)
	}
	if page = c.got(path + "/state"); len(listIn(page["unused"])) != 0 {
		t.Errorf("it is still there: %v", page["unused"])
	}
	stateIs(t, "the connection after it", c.tried("api", name, fixtureConnectionConfig("acc3462", "")), "works")

	source := "def main():\n    \"\"\"Asks who the platform is there.\"\"\"\n    res = platform.call(\"api_invoke_endpoint\", {\"connection\": \"" + name + "\", \"method\": \"GET\", \"path\": \"/v1/whoami\"})\n    platform.result({\"status\": res.get(\"status\")})\n"
	id, _ := c.automation("acc3462-reader", source, nil, nil)
	uses := c.got(path + "/uses")
	if uses["total"] != float64(1) || rows(t, uses, "data")[0]["id"] != id {
		t.Errorf("what uses it: %v", uses)
	}
	if history := c.got("/api/v1/admin/connections/api/" + name + "/sign-in-history"); len(listIn(history["items"])) != 0 {
		t.Errorf("a connection that signs in with a key has a history: %v", history)
	}
	onlyAdministrators(t, path+"/state", path+"/uses", "/api/v1/admin/connections/api/"+name+"/sign-in-history")
}

func TestIssue3462_RefreshingAnMCPServerSaysWhatChanged(t *testing.T) {
	c := connect(t)
	name, _ := mcpConnection2649(t, c)
	status, out := c.rest(http.MethodPost, "/api/v1/admin/gateway/connections/"+name+"/refresh", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("refreshing: %d %v", status, out)
	}
	for _, key := range []string{"added", "removed"} {
		if len(listIn(out[key])) != 0 {
			t.Errorf("nothing changed, and %s is %v", key, out[key])
		}
	}
}
