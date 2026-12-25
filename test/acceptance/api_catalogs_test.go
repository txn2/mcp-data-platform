//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// What the criteria of the APIs and API Catalogs pages share (#3424, #3425,
// #3457 to #3460).

const catalogsAPI = "/api/v1/admin/api-catalogs"

// fixtureSpec is a description with three operations of two topics; without leaves
// one of them out.
func fixtureSpec(without string) string {
	doc := `{"openapi":"3.0.3","info":{"title":"Fixture","version":"1"},"paths":{`
	for _, op := range [][2]string{
		{"whoami", `"/v1/whoami":{"get":{"operationId":"whoami","summary":"Who the fixture thinks the caller is","tags":["Callers"],"responses":{"200":{"description":"ok"}}}}`},
		{"headers", `"/v1/headers":{"get":{"operationId":"headers","summary":"Echo the request headers","tags":["Callers"],"responses":{"200":{"description":"ok"}}}}`},
		{"echo", `"/v1/echo":{"post":{"operationId":"echo","summary":"Echo the body","tags":["Echo"],"requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["text"],"properties":{"text":{"type":"string"}}}}}},"responses":{"200":{"description":"ok"}}}}`},
	} {
		if op[0] != without {
			doc += op[1] + ","
		}
	}
	return doc[:len(doc)-1] + "}}"
}

// catalogMade adds a catalog with a pasted description and deletes it at the
// end.
func (c *client) catalogMade(name, version, content string) map[string]any {
	c.t.Helper()
	out := c.does(http.StatusCreated, http.MethodPost, catalogsAPI+"/add", "", map[string]any{
		"name": name, "version": version, "api_description": map[string]any{"content": content},
	})
	c.t.Cleanup(func() { c.rest(http.MethodDelete, catalogsAPI+"/"+asString(out["id"]), http.NoBody) })
	return out
}

// serviceMade is a connection to the api-test fixture that uses a catalog. It
// is deleted before the catalog is.
func (c *client) serviceMade(catalog string) string {
	c.t.Helper()
	name := endpointName("acc-service")
	route := "/api/v1/admin/connection-instances/api/" + name
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": fixtureConnectionConfig(name, catalog), "description": "Acceptance"}); !succeeded(status) {
		c.t.Fatalf("saving the connection: %d", status)
	}
	c.t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return name
}

// fixtureService is a connection with the operations of fixtureSpec.
func fixtureService(t *testing.T, admin *client) string {
	t.Helper()
	return admin.serviceMade(asString(admin.catalogMade(nonce("acc"), "1", fixtureSpec(""))["id"]))
}

// firstDescription is the first API description of a catalog's page.
func firstDescription(t *testing.T, catalog map[string]any) map[string]any {
	t.Helper()
	list := rows(t, catalog, "api_descriptions")
	if len(list) == 0 {
		t.Fatalf("the catalog has no description: %v", catalog)
	}
	return list[0]
}
