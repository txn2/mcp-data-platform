//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3486: a key's value is shown once, a replaced or deleted key stops
// working at once, and a key made again under the name is another key.
//
// Wire forms: POST /api/v1/admin/api-keys takes a JSON object; PATCH and DELETE
// .../{name} and POST .../{name}/replace carry the version in If-Match.

const keys3486 = "/api/v1/admin/api-keys"

// key3486 makes a key that ends in 7 days and answers its value.
func key3486(t *testing.T, admin *client, with map[string]any) string {
	t.Helper()
	_, value := made3486(t, admin, endpointName("acc-key"), with)
	return value
}

func made3486(t *testing.T, admin *client, name string, with map[string]any) (key map[string]any, value string) {
	t.Helper()
	body := map[string]any{"name": name, "description": "Acceptance", "ends": "7d"}
	for k, v := range with {
		body[k] = v
	}
	status, out := admin.based(http.MethodPost, keys3486, "", body)
	if status != http.StatusCreated || asString(out["value"]) == "" {
		t.Fatalf("making a key: %d", status)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, keys3486+"/"+name, http.NoBody) })
	return asMap(out["key"]), asString(out["value"])
}

// works3486 asks for something every signed-in caller may read.
func works3486(admin *client, value string) bool {
	with := *admin
	with.apiKey = value
	status, _ := with.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
	return status == http.StatusOK
}

func TestIssue3486_AKeyStopsWhenItIsReplacedOrDeleted(t *testing.T) {
	admin := connect(t)
	name := endpointName("acc-key")
	key, value := made3486(t, admin, name, map[string]any{"persona": "inventory-analyst"})
	if !works3486(admin, value) {
		t.Fatal("the new key does not work")
	}
	if one := admin.got(keys3486 + "/" + name); strings.Contains(asJSON(one), value) || one["place"] == nil || one["id"] != key["id"] {
		t.Errorf("the key's page: %s", asJSON(one))
	}
	status, replaced := admin.based(http.MethodPost, keys3486+"/"+name+"/replace", "", map[string]any{})
	if status >= http.StatusBadRequest || works3486(admin, value) || !works3486(admin, asString(replaced["value"])) {
		t.Fatalf("replacing the value: %d", status)
	}
	if asMap(replaced["key"])["id"] != key["id"] {
		t.Error("a replaced key keeps its id")
	}
	if status, _ := admin.rest(http.MethodDelete, keys3486+"/"+name, http.NoBody); status >= http.StatusBadRequest || works3486(admin, asString(replaced["value"])) {
		t.Fatalf("deleting: %d", status)
	}
	again, _ := made3486(t, admin, name, map[string]any{"persona": "inventory-analyst"})
	if again["id"] == key["id"] {
		t.Error("a key made again under the name has the id of the deleted one")
	}
	onlyAdministrators(t, keys3486+"/list", keys3486+"/"+name, keys3486+"/personas")
}

func TestIssue3486_ReservedNamesAreRefused(t *testing.T) {
	admin := connect(t)
	for _, name := range []string{"user:somebody", "User:somebody"} {
		if status, _ := admin.based(http.MethodPost, keys3486, "", map[string]any{"name": name, "persona": "inventory-analyst", "ends": "7d"}); status != http.StatusBadRequest {
			t.Errorf("a key named %s: %d", name, status)
		}
	}
	if out := admin.got(keys3486 + "/name-available?name=user:somebody"); out["available"] != false || asString(out["reason"]) == "" {
		t.Errorf("the name: %v", out)
	}
}
