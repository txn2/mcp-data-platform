//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3476: a GraphQL connection is tried, and the catalogs with a
// schema can be chosen; a setting has an upper limit, and one that was saved
// with more goes on working and is shown as over it.
//
// Wire forms: check takes one JSON object; catalog-choices a query of
// strings. No parameter admits a second form.

func TestIssue3476_AGraphQLConnection(t *testing.T) {
	requireGraphQLUpstream(t)
	c := connect(t)
	free := "acc3476-" + unique1579()
	config := map[string]any{"endpoint_url": issue1277Endpoint(), "connect_timeout": "10s", "call_timeout": "30s"}
	stateIs(t, "the fixture", c.tried("graphql", free, config), "works")
	stateIs(t, "an address nothing answers at", c.tried("graphql", free, with(config, map[string]any{"endpoint_url": "http://localhost:9/graphql"})), "down")
	c.notStored("graphql", free)
	if _, ok := c.got(adminInstances + "catalog-choices?kind=graphql&address=" + q(issue1277Endpoint()))["items"].([]any); !ok {
		t.Error("the catalogs are not a list")
	}
	onlyAdministrators(t, adminInstances+"catalog-choices?kind=graphql")
}

func TestIssue3476_ASettingHasAnUpperLimit(t *testing.T) {
	requireGraphQLUpstream(t)
	c := connect(t)
	config := map[string]any{"endpoint_url": issue1277Endpoint(), "max_query_depth": 1000}
	name := c.connected("graphql", "acc3476", config)
	path := adminInstances + "graphql/" + name
	save := func(change map[string]any) int {
		status, _ := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"config": with(config, change), "description": "Changed."}))
		return status
	}
	for key, over := range map[string]any{"max_query_depth": 1001, "namespace_depth": 11, "connect_timeout": "61m", "call_timeout": 3601, "max_response_bytes": 2<<30 + 1} {
		if status := save(map[string]any{key: over}); status != http.StatusBadRequest {
			t.Errorf("%s over its limit: %d", key, status)
		}
	}
	if over, _ := c.got(path + "/state")["over_limit"].([]any); len(over) != 0 {
		t.Errorf("nothing is over a limit: %v", over)
	}

	if _, err := devDB(t).Exec(`UPDATE connection_instances SET config = jsonb_set(config, '{max_query_depth}', '5000') WHERE kind = 'graphql' AND name = $1`, name); err != nil {
		t.Fatalf("saving a larger value as an earlier release did: %v", err)
	}
	if status := save(map[string]any{"max_query_depth": 5000}); status != http.StatusOK {
		t.Errorf("the stored value is saved again: %d", status)
	}
	stateIs(t, "it", c.tried("graphql", name, with(config, map[string]any{"max_query_depth": 5000})), "works")
	over, _ := c.got(path + "/state")["over_limit"].([]any)
	if len(over) != 1 || over[0].(map[string]any)["key"] != "max_query_depth" || over[0].(map[string]any)["most"] != "1,000" {
		t.Errorf("the page is told what is over its limit: %v", over)
	}
	if status := save(map[string]any{"max_query_depth": 5001}); status != http.StatusBadRequest {
		t.Errorf("a value over the limit is raised: %d", status)
	}
}
