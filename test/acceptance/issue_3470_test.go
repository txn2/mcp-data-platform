//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"testing"
)

// Acceptance for #3470: a connection's settings are tried before they are
// saved, a kept secret only goes to the address it was saved for, and a save
// from an old page is refused.
//
// Wire forms: check and the save take one JSON object; name-available a query
// of strings. No parameter admits a second form.

func TestIssue3470_SettingsAreTriedBeforeTheyAreSaved(t *testing.T) {
	c := connect(t)
	free := "acc3470-" + unique1579()
	stateIs(t, "the fixture", c.tried("api", free, fixtureConnectionConfig(free, "")), "works")
	stateIs(t, "an address nothing answers at", c.tried("api", free, with(fixtureConnectionConfig(free, ""), map[string]any{"base_url": "http://localhost:9"})), "down")
	c.notStored("api", free)
	recorded(t, "connection_check", free, issue1592FixtureKey)

	name := c.connected("api", "acc3470", fixtureConnectionConfig("acc3470", ""))
	kept := with(fixtureConnectionConfig(name, ""), map[string]any{"credential": placeholder})
	stateIs(t, "the kept key at its address", c.tried("api", name, kept), "works")
	again := c.tried("api", name, with(kept, map[string]any{"base_url": "http://127.0.0.1:9282"}))
	stateIs(t, "the kept key at another address", again, "enter_again")
	contains(t, "it", again, "credential")
	stateIs(t, "the kept key for another connection", c.tried("api", free, kept), "enter_again")

	path := "/api/v1/admin/connection-instances/api/" + name
	status, refused := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"config": with(kept, map[string]any{"base_url": "http://127.0.0.1:9282"})}))
	fields, _ := refused["fields"].([]any)
	if status != http.StatusBadRequest || refused["type"] != "urn:mcp-data-platform:problem:enter-secret-again" || !slices.Contains(fields, any("credential")) {
		t.Errorf("saving the kept key at another address: %d %v", status, refused)
	}
	if status, out := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"config": kept})); status != http.StatusOK {
		t.Errorf("saving the kept key at its address: %d %v", status, out)
	}
}

func TestIssue3470_ASaveFromAnOldPageIsRefused(t *testing.T) {
	c := connect(t)
	name := c.connected("api", "acc3470-version", fixtureConnectionConfig("acc3470", ""))
	path := adminInstances + "api/" + name
	version, _ := c.got(path + "/state")["version"].(string)
	body := map[string]any{"config": with(fixtureConnectionConfig(name, ""), map[string]any{"credential": placeholder}), "description": "Changed once."}
	if status, out := c.based(http.MethodPut, path, version, body); status != http.StatusOK || out["version"] == nil || out["version"] == version {
		t.Fatalf("saving: %d %v", status, out)
	}
	if status, _ := c.based(http.MethodPut, path, version, body); status != http.StatusConflict {
		t.Errorf("a save from the old page: %d", status)
	}
	taken := c.got(adminInstances + "name-available?kind=api&name=" + name)
	if taken["available"] != false || taken["reason"] == "" {
		t.Errorf("a name that is taken: %v", taken)
	}
	if out := c.got(adminInstances + "name-available?kind=api&name=Upper"); out["available"] != false {
		t.Errorf("a name with a capital letter: %v", out)
	}
	if out := c.got(adminInstances + "editor"); out["redirect_url"] == "" || out["servers"] == float64(0) {
		t.Errorf("what the editor shows: %v", out)
	}
	onlyAdministrators(t, adminInstances+"editor", adminInstances+"name-available?kind=api&name=x")
	analyst := connectAs(t, devAnalystKey)
	if status, _ := analyst.rest(http.MethodPost, adminInstances+"check", jsonBody(t, map[string]any{"kind": "api", "name": "x", "config": fixtureConnectionConfig("x", "")})); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("an analyst tries a connection: %d", status)
	}
}
