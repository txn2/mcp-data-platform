//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3465: a new GraphQL schema is compared with the one in use
// before it is used.
//
// Wire forms: schema/check and refresh-schema take the schema as the body, in
// the schema language and as an introspection result; both are sent.

const schema3465 = "type Query { orders(first: Int): [String] customer(id: ID!): String }"

func TestIssue3465_ASchemaIsComparedBeforeItIsUsed(t *testing.T) {
	requireGraphQLUpstream(t)
	c := connect(t)
	name := c.connected("graphql", "acc3465", map[string]any{"endpoint_url": issue1277Endpoint(), "connect_timeout": "10s", "call_timeout": "30s"})
	path := adminInstances + "graphql/" + name
	upload := func(route, schema string) (int, map[string]any) {
		return c.rest(http.MethodPost, path+route, strings.NewReader(schema))
	}

	status, before := upload("/refresh-schema", schema3465)
	if status != http.StatusOK || before["operation_count"] != float64(2) {
		t.Fatalf("using a schema: %d %v", status, before)
	}
	next := "type Query { orders(first: Int!): [String] stock: Int }"
	for form, schema := range map[string]string{
		"the schema language": next,
		"introspection": `{"data":{"__schema":{"queryType":{"name":"Query"},"types":[{"kind":"SCALAR","name":"Int"},{"kind":"SCALAR","name":"String"},` +
			`{"kind":"OBJECT","name":"Query","fields":[{"name":"orders","args":[{"name":"first","type":{"kind":"NON_NULL","ofType":{"kind":"SCALAR","name":"Int"}}}],` +
			`"type":{"kind":"LIST","ofType":{"kind":"SCALAR","name":"String"}}},{"name":"stock","args":[],"type":{"kind":"SCALAR","name":"Int"}}]}]}}}`,
	} {
		status, checked := upload("/schema/check", schema)
		totals := asMap(asMap(checked["difference"])["totals"])
		if status != http.StatusOK || totals["removed"] != float64(1) || totals["changed"] != float64(1) || totals["added"] != float64(1) {
			t.Errorf("comparing %s: %d %v", form, status, checked)
		}
	}
	if held := issue1679SchemaState(t, c, name); held["schema_hash"] != before["schema_hash"] {
		t.Error("a comparison changed the schema")
	}
	if status, _ := upload("/refresh-schema?held=another", next); status != http.StatusConflict {
		t.Errorf("a schema compared with another one is used: %d", status)
	}
	if status, _ := upload("/schema/check", "type {"); status != http.StatusBadRequest {
		t.Errorf("no schema answers %d", status)
	}
	hash, _ := before["schema_hash"].(string)
	if status, out := upload("/refresh-schema?held="+hash, next); status != http.StatusOK || out["operation_count"] != float64(2) {
		t.Errorf("using it: %d %v", status, out)
	}
	recorded(t, "graphql_schema_change", name, "")
	onlyAdministrators(t, path+"/schema", path+"/used-by")
}
