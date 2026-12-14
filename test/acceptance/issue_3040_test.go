//go:build integration

package acceptance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Acceptance for #3040: a table read through one connection is read for every
// connection to the same engine, and for no other engine.
//
// Wire forms: trino_describe_table takes connection, catalog, schema and table
// as strings; trino_query takes connection and sql as strings; fetch takes
// reference and purpose as strings; all sent as literal tools/call params. The
// connection route takes a JSON object whose config is an object.

// second3040 is another connection to the engine conn1918 is on.
const second3040 = "acme-staging"

func describe3040(t *testing.T, c *client, conn, schema, table string) {
	t.Helper()
	if res, text := issue2386Raw(t, c, "trino_describe_table", map[string]any{
		"connection": conn, "catalog": "memory", "schema": schema, "table": table,
	}); res.IsError {
		t.Fatalf("trino_describe_table on %s: %s", conn, text)
	}
}

// query3040 selects a column of the table on a connection and reports whether
// the schema gate refused it, failing on any other refusal.
func query3040(t *testing.T, c *client, conn, schema, table string) (refused bool) {
	t.Helper()
	args := issue2386Query(schema, table)
	args["connection"] = conn
	res, text := issue2386Raw(t, c, "trino_query", args)
	if res.IsError && !strings.HasPrefix(text, "SCHEMA_REQUIRED") {
		t.Fatalf("the query on %s failed: %s", conn, text)
	}
	return res.IsError
}

// otherEngine3040 stores a connection the platform has no way to know is the
// same Trino: the gate tells engines apart by their configured address, and
// this one is written differently.
func otherEngine3040(t *testing.T, c *client, name string) {
	t.Helper()
	_, port := issue1888Trino()
	path := "/api/v1/admin/connection-instances/trino/" + name
	status, body := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{
		"description": "Acceptance: a Trino at another address.",
		"config":      map[string]any{"host": "127.0.0.1", "port": port, "ssl": false, "user": "dev", "catalog": "memory", "schema": "default"},
	}))
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, path, http.NoBody) })
	if status != http.StatusOK {
		t.Fatalf("storing connection %s answered %d: %v", name, status, body)
	}
	for _, r := range replicas(t) {
		waitFor(t, "connection "+name+" on "+r.name, func() (bool, string) {
			res, text, err := connectAt(t, r.base, devAPIKey()).callRaw("trino_browse", map[string]any{"connection": name})
			return err == nil && !res.IsError, text
		})
	}
}

func TestIssue3040_ADescribeOnOneConnectionOpensTheTableOnTheOther(t *testing.T) {
	c := connect(t)
	schema, table := issue2386Table(t, c)
	describe3040(t, c, conn1918, schema, table)
	if query3040(t, c, second3040, schema, table) {
		t.Error("the table was read on one connection and refused on the other connection to its engine")
	}
}

func TestIssue3040_AFetchOnOneConnectionOpensTheTableOnTheOther(t *testing.T) {
	c := connect(t)
	schema, table := issue2386Table(t, c)
	store, db := issue1917Store(t)
	ref := catalog.DatasetRef("trino", conn1918, "memory", schema, table)
	if _, err := store.PutDataset(context.Background(), catalog.DatasetInput{
		Ref: ref, Type: catalog.DatasetTable,
		Columns: []catalog.ColumnInput{{Name: "p_id", DataType: "bigint"}, {Name: "id", DataType: "bigint"}, {Name: "amount", DataType: "decimal(12,2)"}},
	}); err != nil {
		t.Fatalf("PutDataset: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM catalog_entities WHERE reference = $1", ref.String())
	})
	if res, text := issue2386Raw(t, c, "fetch", map[string]any{"reference": ref.String()}); res.IsError {
		t.Fatalf("fetch: %s", text)
	}
	if query3040(t, c, second3040, schema, table) {
		t.Error("the table was fetched on one connection and refused on the other connection to its engine")
	}
}

func TestIssue3040_AnotherEnginesTableIsStillRefusedUntilItIsRead(t *testing.T) {
	c := connect(t)
	schema, table := issue2386Table(t, c)
	other := "acc-3040-" + unique1579()
	otherEngine3040(t, c, other)

	reader := connect(t)
	describe3040(t, reader, conn1918, schema, table)
	if !query3040(t, reader, other, schema, table) {
		t.Fatal("a table of the same name on another engine was opened by a read on the first")
	}
	reader = connect(t)
	describe3040(t, reader, conn1918, schema, table)
	describe3040(t, reader, other, schema, table)
	if query3040(t, reader, other, schema, table) {
		t.Error("the other engine's table was refused after it was read")
	}
}

func TestIssue3040_AnUnreadTableIsRefusedOnBoth(t *testing.T) {
	admin := connect(t)
	for _, conn := range []string{conn1918, second3040} {
		// A table each: the refusal delivers the columns, which is a read.
		schema, table := issue2386Table(t, admin)
		if !query3040(t, connect(t), conn, schema, table) {
			t.Errorf("a table nobody read was queried on %s", conn)
		}
	}
}

func TestIssue3040_APersonaWithoutTheConnectionIsRefusedIt(t *testing.T) {
	admin := connect(t)
	schema, table := issue2386Table(t, admin)
	c, _ := persona2880(t, admin, "acc3040", conn1918)
	describe3040(t, c, conn1918, schema, table)
	args := issue2386Query(schema, table)
	args["connection"] = second3040
	res, text := issue2386Raw(t, c, "trino_query", args)
	if !res.IsError || strings.HasPrefix(text, "SCHEMA_REQUIRED") {
		t.Fatalf("a connection outside the persona answered: %s", text)
	}
	if strings.Contains(text, "p_id") {
		t.Errorf("the refusal carries the table's columns: %s", text)
	}
}
