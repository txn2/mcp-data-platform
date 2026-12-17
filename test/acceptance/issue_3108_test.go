//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Issue #3108: trino_export to a managed resource with no description derived
// one from the whole query, and a query over 2,000 characters failed on that
// description before it ran. A derived description is now cut to fit and marked;
// a caller's own description over the cap is refused naming description.
//
// Wire forms: `sql`, `description`, `name` and `format` are strings, one form
// each; `resource` is a typed object with additionalProperties false, so the
// object is the only form its schema admits (#1663 asserts the string form is
// refused). Each criterion sends literal tools/call params through the client.

const issue3108Purpose = "Acceptance for #3108: a long query exported to a resource."

// issue3108LongSQL is a query of at least n characters whose result is one row.
func issue3108LongSQL(n int) string {
	var b strings.Builder
	b.WriteString("SELECT 1 AS one")
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, ", %d AS column_with_a_long_descriptive_name_%d", i, i)
	}
	return b.String()
}

// TestIssue3108_ALongQueryExportsWithAShortenedDescription is the first
// criterion: a 5,000-character query with no description lands, and the stored
// description is at most 2,000 characters and starts with the derived prefix.
func TestIssue3108_ALongQueryExportsWithAShortenedDescription(t *testing.T) {
	c := connect(t)
	filename := fmt.Sprintf("acc-3108-%d.csv", time.Now().UnixNano())
	sql := issue3108LongSQL(5000)
	if utf8.RuneCountInString(sql) < 5000 {
		t.Fatalf("the query is only %d characters", utf8.RuneCountInString(sql))
	}
	out := c.call("trino_export", map[string]any{
		"sql": sql, "format": "csv", "name": "Acceptance 3108",
		"resource": map[string]any{"path": "acceptance/issue-3108", "filename": filename},
		"purpose":  issue3108Purpose,
	})
	landing, _ := out["resource"].(map[string]any)
	reference, _ := landing["reference"].(string)
	if reference == "" {
		t.Fatalf("the export did not land a resource: %v", out)
	}
	got := c.call("manage_resource", map[string]any{"action": "get", "reference": reference})
	record, _ := got["resource"].(map[string]any)
	desc, _ := record["description"].(string)
	if n := utf8.RuneCountInString(desc); n == 0 || n > 2000 {
		t.Fatalf("stored description is %d characters; want 1..2000: %q", n, desc)
	}
	if !strings.HasPrefix(desc, "Exported by trino_export from: SELECT 1 AS one") {
		t.Errorf("description does not start with the derived prefix: %q", desc[:80])
	}
	if !strings.HasSuffix(desc, "(query shortened)") {
		t.Errorf("description does not say the query was shortened: …%q", desc[len(desc)-60:])
	}
}

// TestIssue3108_ACallersLongDescriptionIsRefusedNamingIt is the second
// criterion: the caller's own 2,500-character description is refused, naming
// description, and nothing is written.
func TestIssue3108_ACallersLongDescriptionIsRefusedNamingIt(t *testing.T) {
	c := connect(t)
	filename := fmt.Sprintf("acc-3108-own-%d.csv", time.Now().UnixNano())
	res, text, err := c.callRaw("trino_export", map[string]any{
		"sql": "SELECT 1 AS one", "format": "csv", "name": "Acceptance 3108 own",
		"description": strings.Repeat("d", 2500),
		"resource":    map[string]any{"path": "acceptance/issue-3108", "filename": filename},
		"purpose":     issue3108Purpose,
	})
	if err != nil {
		t.Fatalf("trino_export: transport error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("a 2,500-character description was accepted: %s", text)
	}
	if !strings.Contains(text, "description") || !strings.Contains(text, "2000") {
		t.Errorf("the refusal does not name description and its limit: %s", text)
	}
	got := c.call("manage_resource", map[string]any{"action": "get", "path": "acceptance/issue-3108", "filename": filename})
	if found, _ := got["found"].(bool); found {
		t.Errorf("a refused export wrote the file: %v", got)
	}
}

// TestIssue3108_AnAssetExportIsUnchanged is the third criterion: the default
// destination, a portal asset, still exports a query with no description.
func TestIssue3108_AnAssetExportIsUnchanged(t *testing.T) {
	c := connect(t)
	out := c.call("trino_export", map[string]any{
		"sql": "SELECT 1 AS one", "format": "csv", "name": fmt.Sprintf("Acceptance 3108 asset %d", time.Now().UnixNano()),
		"purpose": issue3108Purpose,
	})
	id, _ := out["asset_id"].(string)
	if id == "" {
		t.Fatalf("the default destination did not write an asset: %v", out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
}
