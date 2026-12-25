//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3477: an API connection offers the catalogs that fit its
// address, one that carries its own description moves it into a catalog, and its
// time and size settings have upper limits.
//
// Wire forms: catalog-choices takes a query of strings; description-to-catalog
// takes no body. The times of a connection are a text such as "61m" or a number
// of seconds, and both are sent.

func TestIssue3477_TheCatalogsOfAnAddress(t *testing.T) {
	c := connect(t)
	createMultiSpecConnection(t, c)
	items := rows(t, c.got(adminInstances+"catalog-choices?kind=api&address="+q(issue1592FixtureURL)), "items")
	if len(items) == 0 {
		t.Fatal("no catalog is offered")
	}
	unfit := false
	for _, i := range items {
		if i["fits"] == true && unfit {
			t.Fatal("a catalog that fits the address comes after one that does not")
		}
		unfit = unfit || i["fits"] != true
	}
}

func TestIssue3477_ADescriptionMovesIntoACatalog(t *testing.T) {
	c := connect(t)
	name := c.connected("api", "acc3477", with(fixtureConnectionConfig("acc3477", ""), map[string]any{"openapi_spec": issue1592IdentitySpec}))
	path := adminInstances + "api/" + name
	status, out := c.rest(http.MethodPost, path+"/description-to-catalog", http.NoBody)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("moving the description: %d %v", status, out)
	}
	id, _ := out["id"].(string)
	if config := asMap(c.got(path)["config"]); id == "" || config["catalog_id"] != nil || config["openapi_spec"] == nil {
		t.Fatalf("making catalog %q changed the connection: %v", id, config)
	}
	t.Cleanup(func() {
		c.rest(http.MethodDelete, path, http.NoBody)
		c.rest(http.MethodDelete, "/api/v1/admin/api-catalogs/"+id, http.NoBody)
	})
	// The person chooses the catalog and saves.
	if status := c.restJSON(http.MethodPut, path, map[string]any{"config": fixtureConnectionConfig("acc3477", id), "description": "Changed."}); status != http.StatusOK {
		t.Fatalf("choosing the catalog: %d", status)
	}
	if config := asMap(c.got(path)["config"]); config["catalog_id"] != id || config["openapi_spec"] != nil {
		t.Errorf("the connection with the catalog: %v", config)
	}
	if status, _ := c.rest(http.MethodPost, path+"/description-to-catalog", http.NoBody); status != http.StatusNotFound {
		t.Errorf("a connection without one of its own: %d", status)
	}
}

// A new value over a limit is refused. One that is stored already works, can be
// saved again as it is, and the page is told that it is over the limit.
func TestIssue3477_ASettingHasAnUpperLimit(t *testing.T) {
	c := connect(t)
	config := fixtureConnectionConfig("acc3477", "")
	name := c.connected("api", "acc3477", config)
	path := adminInstances + "api/" + name
	save := func(change map[string]any) int {
		status, _ := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"config": with(config, change), "description": "Changed."}))
		return status
	}
	for _, over := range []map[string]any{{"connect_timeout": "61m"}, {"call_timeout": 3601}, {"max_response_bytes": 2<<30 + 1}} {
		if status := save(over); status != http.StatusBadRequest {
			t.Errorf("%v is over its limit: %d", over, status)
		}
	}
	if status := save(map[string]any{"connect_timeout": 3600, "call_timeout": "1h", "max_response_bytes": 2 << 30}); status != http.StatusOK {
		t.Errorf("the limits themselves: %d", status)
	}
	if over, _ := c.got(path + "/state")["over_limit"].([]any); len(over) != 0 {
		t.Errorf("nothing is over a limit: %v", over)
	}

	if _, err := devDB(t).Exec(`UPDATE connection_instances SET config = jsonb_set(config, '{call_timeout}', '"2h"') WHERE kind = 'api' AND name = $1`, name); err != nil {
		t.Fatalf("storing a larger value: %v", err)
	}
	if status := save(map[string]any{"call_timeout": "2h"}); status != http.StatusOK {
		t.Errorf("the stored value is saved again: %d", status)
	}
	stateIs(t, "it", c.tried("api", name, with(config, map[string]any{"call_timeout": "2h"})), "works")
	over := rows(t, c.got(path+"/state"), "over_limit")
	if len(over) != 1 || over[0]["key"] != "call_timeout" || over[0]["most"] != "1 hour" {
		t.Errorf("the page is told what is over its limit: %v", over)
	}
	if status := save(map[string]any{"call_timeout": "3h"}); status != http.StatusBadRequest {
		t.Errorf("a value over the limit is raised: %d", status)
	}
}
