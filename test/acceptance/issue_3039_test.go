//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Acceptance for #3039: a table whose entry on one connection was retired is
// answered by its live entry on another connection to the same engine, for a
// caller who reaches that connection, and for no one else.
//
// Wire forms: trino_describe_table takes connection, catalog, schema and table
// as strings; fetch takes reference and purpose as strings; apply_knowledge
// takes action, sink and entity_urn as strings, confirm as a boolean, changes
// as a list of objects of strings, and page as an object whose references are a
// list of strings, each sent as literal tools/call params. The portal reads
// GET /api/v1/portal/catalog/dataset?ref= and
// GET /api/v1/portal/knowledge-pages/{id}/refs; the catalog settings route
// takes `exclusions`, an array of objects.

const (
	// retiredConn3039 is the connection whose entry each criterion retires;
	// liveConn3039 is another connection to its engine.
	retiredConn3039 = "acme-costed"
	liveConn3039    = conn1918

	oldText3039  = "What the retired copy last said of orders."
	oldCol3039   = "What the retired copy last said of the amount."
	liveText3039 = "The live words about orders."
	liveCol3039  = "The live words about the amount."
)

// table3039 is a table with an entry on retiredConn3039, retired the way a
// deployment retires one: an administrator excluded its schema there, and a
// scan followed.
type table3039 struct {
	schema        string
	retired, live catalog.Ref
}

// retire3039 catalogs memory.<schema>.orders, describes it on retiredConn3039
// and on liveConn3039, then keeps its schema on the connections keep names and
// excludes it on every other. It returns once the catalog says so.
func retire3039(t *testing.T, c *client, keep ...string) table3039 {
	t.Helper()
	schema := schema1918(t, c, "3039", "orders")
	exec1918(c, "CREATE TABLE memory."+schema+".orders (id bigint, amount double)")
	tb := table3039{
		schema:  schema,
		retired: catalog.DatasetRef("trino", retiredConn3039, "memory", schema, "orders"),
		live:    catalog.DatasetRef("trino", liveConn3039, "memory", schema, "orders"),
	}
	scan1918(t, c)
	await3039(t, "every connection's entry", func() bool { return live3039(t, tb.retired) && live3039(t, tb.live) })
	issue1920Apply(t, c, tb.retired.String(),
		issue1920Change("update_description", "", oldText3039), issue1920Change("update_description", "column:amount", oldCol3039))
	issue1920Apply(t, c, tb.live.String(),
		issue1920Change("update_description", "", liveText3039), issue1920Change("update_description", "column:amount", liveCol3039))

	status, original := c.rest(http.MethodGet, "/api/v1/admin/catalog/settings", nil)
	if status != http.StatusOK {
		t.Fatalf("reading the catalog settings: %d %v", status, original)
	}
	before, _ := original["exclusions"].([]any)
	put := func(exclusions []any) {
		status, out := c.rest(http.MethodPut, "/api/v1/admin/catalog/settings", jsonBody(t, map[string]any{"scan_interval": original["scan_interval"], "exclusions": exclusions}))
		if status != http.StatusOK {
			t.Fatalf("saving the catalog settings: %d %v", status, out)
		}
	}
	excluded := append([]any{}, before...)
	_, scanned := c.rest(http.MethodGet, "/api/v1/admin/catalog/scans", nil)
	scans, _ := scanned["scans"].([]any)
	for _, raw := range scans {
		s, _ := raw.(map[string]any)
		conn := asString(s["connection"])
		if s["connection_kind"] != "trino" || slices.Contains(keep, conn) {
			continue
		}
		excluded = append(excluded, map[string]any{"connection_kind": "trino", "connection": conn, "entries": []any{"memory." + schema}})
	}
	put(excluded)
	t.Cleanup(func() { put(append([]any{}, before...)) })
	scan1918(t, c)
	await3039(t, "only the kept connections' entries live", func() bool {
		n := issue1904Count(t, devDB(t), `SELECT count(*) FROM catalog_entities
			WHERE kind = 'dataset' AND removed_at IS NULL AND reference LIKE '%memory.'||$1||'.orders)'`, schema)
		return n == len(keep) && !live3039(t, tb.retired)
	})
	return tb
}

func live3039(t *testing.T, ref catalog.Ref) bool {
	t.Helper()
	return issue1904Count(t, devDB(t), `SELECT count(*) FROM catalog_entities WHERE reference = $1 AND removed_at IS NULL`, ref.String()) == 1
}

// liveAt3039 counts the connections whose entry for a Trino table is live.
func liveAt3039(t *testing.T, path string) int {
	t.Helper()
	return issue1904Count(t, devDB(t), `SELECT count(*) FROM catalog_entities
		WHERE kind = 'dataset' AND connection_kind = 'trino' AND path = $1 AND removed_at IS NULL`, path)
}

// await3039 polls for what a scan leaves behind, up to a scan's own bound.
func await3039(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(scanTimeout)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %s", what, scanTimeout)
		}
		time.Sleep(2 * time.Second)
	}
}

// describe3039 describes a table as key's caller in a session of its own, so
// no earlier answer shortens this one, and returns everything it was sent.
func describe3039(t *testing.T, key, conn, schema, table string) string {
	t.Helper()
	res, text := issue2386Raw(t, connectAs(t, key), "trino_describe_table", map[string]any{
		"connection": conn, "catalog": "memory", "schema": schema, "table": table,
	})
	if res.IsError {
		t.Fatalf("trino_describe_table on %s: %s", conn, text)
	}
	return text
}

func fetched3039(t *testing.T, key string, ref catalog.Ref) string {
	t.Helper()
	return asJSON(issue1917Document(t, connectAs(t, key), ref.String()))
}

func dataset3039(t *testing.T, c *client, ref catalog.Ref) map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/catalog/dataset?ref="+url.QueryEscape(ref.String()), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the portal's dataset %s: %d %v", ref, status, out)
	}
	return out
}

// citing3039 is a knowledge page whose one reference is ref, written as c.
func citing3039(t *testing.T, c *client, ref catalog.Ref) string {
	t.Helper()
	slug := "acc-3039-" + unique1579()
	made := c.call("apply_knowledge", apply2917(map[string]any{
		"slug": slug, "title": "Acceptance " + slug, "body": "How orders are counted.", "references": []string{ref.String()}, "force_new": true,
	}))
	id := asString(made["page_id"])
	t.Cleanup(func() { _, _ = connect(t).rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+id, http.NoBody) })
	return id
}

func refs3039(t *testing.T, c *client, pageID string) string {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+pageID+"/refs", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the page's references: %d %v", status, out)
	}
	return asJSON(out)
}

// carries3039 fails unless text holds each of want and none of never.
func carries3039(t *testing.T, where, text string, want, never []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s does not carry %q:\n%s", where, w, text)
		}
	}
	for _, n := range never {
		if strings.Contains(text, n) {
			t.Errorf("%s carries %q:\n%s", where, n, text)
		}
	}
}

// derived3039 is a table made from the retired copy's table, cataloged on
// conn, that nothing describes: its amount column can only inherit.
func derived3039(t *testing.T, c *client, conn string, from catalog.Ref) (schema string) {
	t.Helper()
	schema = schema1918(t, c, "3039d", "derived")
	exec1918(c, "CREATE TABLE memory."+schema+".derived (amount double)")
	store, db := issue1917Store(t)
	ref := catalog.DatasetRef("trino", conn, "memory", schema, "derived")
	if _, err := store.PutDataset(context.Background(), catalog.DatasetInput{
		Ref: ref, Type: catalog.DatasetTable, Columns: []catalog.ColumnInput{{Name: "amount", DataType: "double"}},
	}); err != nil {
		t.Fatalf("PutDataset: %v", err)
	}
	if err := store.AddEdges(context.Background(), []catalog.Edge{{
		Source: from.String(), Target: ref.String(), WriterKind: catalog.WriterSQL, WrittenBy: "acceptance@example.com", WrittenAt: time.Now(),
	}}); err != nil {
		t.Fatalf("AddEdges: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM catalog_lineage WHERE target_ref = $1", ref.String())
		_, _ = db.ExecContext(context.Background(), "DELETE FROM catalog_entities WHERE reference = $1", ref.String())
	})
	return schema
}

// TestIssue3039_ARetiredCopyIsAnsweredByTheLiveEntry is the caller who reaches
// both connections, an administrator: every read of the retired copy carries
// the live entry's words and names it, a correction reaches both connections,
// a derived column inherits the live words, a citation under the retired
// connection is kept, and the portal links to the live entry.
func TestIssue3039_ARetiredCopyIsAnsweredByTheLiveEntry(t *testing.T) {
	c := connectFor(t, 2*scanTimeout+time.Minute)
	key := devAPIKey()
	tb := retire3039(t, c, liveConn3039)
	old := []string{oldText3039, oldCol3039}

	carries3039(t, "describe through the retired connection", describe3039(t, key, retiredConn3039, tb.schema, "orders"),
		[]string{liveText3039, liveCol3039, tb.live.String(), "retired on"}, old)
	carries3039(t, "fetch of the retired reference", fetched3039(t, key, tb.retired), []string{liveText3039, liveCol3039, tb.live.String(), "retired on"}, old)

	// The correction is sent under the retired reference, as an agent holding
	// it would, and is the live entry's.
	const corrected = "Corrected: one row per order line."
	out := issue1920Apply(t, c, tb.retired.String(), issue1920Change("update_description", "", corrected))
	carries3039(t, "the apply", asJSON(out), []string{tb.live.String()}, nil)
	for _, conn := range []string{retiredConn3039, liveConn3039} {
		carries3039(t, "describe on "+conn+" after the correction", describe3039(t, key, conn, tb.schema, "orders"), []string{corrected}, append(old, liveText3039))
	}

	derived := derived3039(t, c, liveConn3039, tb.retired)
	carries3039(t, "a column derived from the retired copy", describe3039(t, key, liveConn3039, derived, "derived"), []string{liveCol3039}, old)

	if refs := refs3039(t, c, citing3039(t, c, tb.retired)); !strings.Contains(refs, "memory."+tb.schema+".orders") {
		t.Errorf("the page citing the retired reference lost its citation: %s", refs)
	}

	view := dataset3039(t, c, tb.retired)
	if view["live_reference"] != tb.live.String() || asString(view["removed_at"]) == "" {
		t.Errorf("the portal's retired entry: live_reference %v, removed_at %v", view["live_reference"], view["removed_at"])
	}
	if got, ok := dataset3039(t, c, tb.live)["live_reference"]; ok {
		t.Errorf("a live entry names another as its live one: %v", got)
	}
}

// TestIssue3039_ACallerWhoCannotReachTheLiveEntryIsToldOnlyThatItIsRetired:
// a persona holding only the retired copy's connection reads the date, and
// neither the live entry's words nor its reference nor its connection, from
// any surface: describe, fetch, an inherited column, the portal, a citation,
// or a refused write.
func TestIssue3039_ACallerWhoCannotReachTheLiveEntryIsToldOnlyThatItIsRetired(t *testing.T) {
	admin := connectFor(t, 2*scanTimeout+time.Minute)
	tb := retire3039(t, admin, liveConn3039)
	derived := derived3039(t, admin, retiredConn3039, tb.retired)
	c, _ := persona2880(t, admin, "acc3039", retiredConn3039)
	hidden := []string{liveText3039, liveCol3039, liveConn3039}

	described := describe3039(t, c.apiKey, retiredConn3039, tb.schema, "orders")
	carries3039(t, "describe", described, []string{"retired on"}, append(hidden, oldText3039, oldCol3039))
	carries3039(t, "fetch", fetched3039(t, c.apiKey, tb.retired), []string{"retired on"}, append(hidden, oldText3039, oldCol3039))
	carries3039(t, "an inherited column", describe3039(t, c.apiKey, retiredConn3039, derived, "derived"), nil, append(hidden, oldCol3039))
	view := dataset3039(t, c, tb.retired)
	if _, ok := view["live_reference"]; ok || asString(view["removed_at"]) == "" {
		t.Errorf("the portal's retired entry: live_reference %v, removed_at %v", view["live_reference"], view["removed_at"])
	}
	carries3039(t, "the portal's retired entry", asJSON(view), nil, hidden)
	carries3039(t, "a citation", refs3039(t, c, citing3039(t, c, tb.retired)), []string{tb.schema}, hidden)

	res, text, err := c.callRaw("apply_knowledge", map[string]any{
		"action": "apply", "entity_urn": tb.retired.String(), "confirm": true,
		"changes": []map[string]any{issue1920Change("update_description", "", "Written where nobody reads it.")},
	})
	if err != nil || !res.IsError {
		t.Fatalf("a write to a retired entry whose live one is out of reach was accepted: %v %s", err, text)
	}
	carries3039(t, "the refused write", text, []string{"retired on"}, hidden)
	if status, out := c.rest(http.MethodGet, "/api/v1/portal/catalog/dataset?ref="+url.QueryEscape(tb.live.String()), http.NoBody); status != http.StatusNotFound {
		t.Errorf("the live entry answered %d to a caller who does not reach it: %v", status, out)
	}
}

// TestIssue3039_WithNoLiveEntryOnTheEngineTheRetiredOneAnswers: the entry's
// last words are returned with the day it was retired, and a live entry of the
// same name on another engine is neither used nor named.
func TestIssue3039_WithNoLiveEntryOnTheEngineTheRetiredOneAnswers(t *testing.T) {
	c := connectFor(t, 2*scanTimeout+time.Minute)
	other := "acc-3039-" + unique1579()
	otherEngine3040(t, c, other)
	tb := retire3039(t, c, other)
	elsewhere := catalog.DatasetRef("trino", other, "memory", tb.schema, "orders")
	if !live3039(t, elsewhere) {
		t.Fatalf("%s is not live, so the criterion proves nothing", elsewhere)
	}
	issue1920Apply(t, c, elsewhere.String(), issue1920Change("update_description", "", "Another engine's orders."))

	retiredOn := "retired on " + retiredDay3039(t, tb.retired)
	never := []string{other, "Another engine's orders.", liveText3039}
	carries3039(t, "describe", describe3039(t, devAPIKey(), retiredConn3039, tb.schema, "orders"), []string{oldText3039, oldCol3039, retiredOn}, never)
	carries3039(t, "fetch", fetched3039(t, devAPIKey(), tb.retired), []string{oldText3039, oldCol3039, retiredOn}, never)
	if got, ok := dataset3039(t, c, tb.retired)["live_reference"]; ok {
		t.Errorf("the portal links the retired entry to %v", got)
	}
}

// retiredDay3039 is the day the catalog says the entry was retired, in UTC.
func retiredDay3039(t *testing.T, ref catalog.Ref) string {
	t.Helper()
	var at time.Time
	if err := devDB(t).QueryRowContext(t.Context(), "SELECT removed_at FROM catalog_entities WHERE reference = $1", ref.String()).Scan(&at); err != nil {
		t.Fatalf("when %s was retired: %v", ref, err)
	}
	return at.UTC().Format(time.DateOnly)
}

// TestIssue3039_AnUnregisteredTableLeavesNoLiveCopy: a registered table that a
// scan cataloged on the engine's other connections is removed on all of them
// when it is unregistered, with no scan between.
func TestIssue3039_AnUnregisteredTableLeavesNoLiveCopy(t *testing.T) {
	c := connectFor(t, 2*scanTimeout+time.Minute)
	stamp := fmt.Sprint(time.Now().UnixNano())
	upload := c.call("manage_resource", map[string]any{
		"action": "create", "display_name": "Acceptance 3039 " + stamp, "description": "Acceptance #3039: a CSV registered as a table.",
		"filename": "acc-3039-" + stamp + ".csv", "path": "acceptance/issue-3039", "content_type": "text/csv", "content": "region,units\nnorth,10\n",
	})
	t.Cleanup(func() {
		_, _ = connect(t).rest(http.MethodDelete, "/api/v1/resources/"+asString(upload["resource_id"]), http.NoBody)
	})
	registered := c.call("manage_table", map[string]any{
		"action": "register", "reference": upload["reference"], "connection": scratchResourceConnection, "table_name": "acc_3039_" + stamp,
	})
	path := asString(registered["query_table"])
	unregister := func(c *client) {
		_, _, _ = c.callRaw("manage_table", map[string]any{"action": "unregister", "registration_id": registered["registration_id"]})
	}
	t.Cleanup(func() { unregister(connect(t)) })
	scan1918(t, c)
	if n := liveAt3039(t, path); n < 2 {
		t.Fatalf("%d connections list %s after a scan, want the registration's and another", n, path)
	}
	unregister(c)
	if n := liveAt3039(t, path); n != 0 {
		t.Errorf("%d connections still list %s after it was unregistered", n, path)
	}
}
