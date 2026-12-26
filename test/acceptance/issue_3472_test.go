//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3472: a Trino connection is tried, its catalogs and schemas
// can be chosen, and a changed setting works without a restart.
//
// Wire forms: check takes one JSON object, port as a number and as a string,
// the two forms the editor has sent; trino_query takes strings.

func TestIssue3472_ATrinoConnection(t *testing.T) {
	c := connect(t)
	free := "acc3472-" + unique1579()
	config := trinoConfig()
	out := c.tried("trino", free, config)
	stateIs(t, "the dev stack's Trino", out, "works")
	names := asMap(out["names"])
	contains(t, "its catalogs", names["catalogs"], "memory")
	contains(t, "its schemas", names["schemas"], "default")
	stateIs(t, "a port nothing answers at", c.tried("trino", free, with(config, map[string]any{"port": 9})), "down")
	c.notStored("trino", free)

	name := c.connected("trino", "acc3472", config)
	ask := func(want string) {
		t.Helper()
		waitFor(t, "a query on "+name, func() (bool, string) {
			res, text, err := c.callRaw("trino_query", map[string]any{"connection": name, "sql": "SELECT current_schema AS s", "purpose": "Acceptance #3472: a changed setting without a restart."})
			return err == nil && !res.IsError && containsAny(text, want), text
		})
	}
	ask("default")
	if status := c.restJSON("PUT", adminInstances+"trino/"+name, map[string]any{"config": with(config, map[string]any{"schema": "information_schema"}), "description": "Changed."}); status != 200 {
		t.Fatalf("changing the schema: %d", status)
	}
	ask("information_schema")
}
