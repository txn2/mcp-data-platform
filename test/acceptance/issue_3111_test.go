//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Acceptance for #3111: fetch reads part of a dataset record. include names
// the parts (description, columns, columns:<name>, incidents, tags, glossary,
// owners, lineage); a value that is not one is refused naming them; without
// include the whole record comes back as before. Lineage lists at most 200
// edges each way with the totals walked. apply_knowledge's resulting_state
// also carries the columns and incidents the apply changed.
//
// Wire forms: fetch takes reference as a string and include as a JSON array of
// strings (one form, sent with one element and with several); apply_knowledge
// takes action and entity_urn as strings, confirm as a JSON boolean and changes
// as a JSON array of objects, sent as literal tools/call params.

// purpose3111 is the purpose a dataset fetch must carry.
const purpose3111 = "Acceptance #3111: read only the named parts of a dataset's document."

// fetch3111 fetches ref with include and returns the document's content.
func fetch3111(t *testing.T, c *client, ref string, include ...string) map[string]any {
	t.Helper()
	args := map[string]any{"reference": ref, "purpose": purpose3111}
	if len(include) > 0 {
		args["include"] = include
	}
	out := c.call("fetch", args)
	doc, _ := out["document"].(map[string]any)
	content, ok := doc["content"].(map[string]any)
	if out["found"] != true || !ok {
		t.Fatalf("fetch %s include %v: %v", ref, include, out)
	}
	return content
}

func TestIssue3111_IncludeReturnsOnlyTheNamedParts(t *testing.T) {
	c := connect(t)
	ref := issue1920Dataset(t)
	issue1920Apply(t, c, ref.String(), issue1920Change("update_description", "", "Orders placed online."),
		issue1920Change("update_description", "column:amount", "Total in USD."))

	got := fetch3111(t, c, ref.String(), "description", "columns:amount")
	if got["description"] != "Orders placed online." {
		t.Errorf("description: %v", got["description"])
	}
	cols, _ := got["columns"].([]any)
	if len(cols) != 1 || cols[0].(map[string]any)["name"] != "amount" {
		t.Fatalf("columns:amount returned %v", got["columns"])
	}
	for _, absent := range []string{"upstream", "downstream", "aspects", "tags", "incidents", "query_availability"} {
		if _, ok := got[absent]; ok {
			t.Errorf("a part not asked for came back: %s", absent)
		}
	}

	whole := fetch3111(t, c, ref.String())
	for _, present := range []string{"columns", "aspects", "upstream", "downstream"} {
		if _, ok := whole[present]; !ok {
			t.Errorf("without include the record lacks %s: %v", present, whole)
		}
	}
}

func TestIssue3111_AnUnknownPartIsRefusedNamingTheAcceptedOnes(t *testing.T) {
	c := connect(t)
	ref := issue1920Dataset(t)
	for _, include := range [][]string{{"schema"}, {"description", "lineage_depth"}} {
		res, text, err := c.callRaw("fetch", map[string]any{"reference": ref.String(), "include": include, "purpose": purpose3111})
		if err != nil || !res.IsError {
			t.Fatalf("include %v was not refused: %v %s", include, err, text)
		}
		if !strings.Contains(text, "description, columns, incidents, tags, glossary, owners, lineage") {
			t.Errorf("the refusal of %v does not name the accepted parts: %s", include, text)
		}
	}
	res, text, err := c.callRaw("fetch", map[string]any{"reference": ref.String(), "include": []string{"columns:missing"}, "purpose": purpose3111})
	if err != nil || !res.IsError || !strings.Contains(text, `no column "missing"`) {
		t.Errorf("a column the dataset lacks was not refused by name: %v %s", err, text)
	}
}

func TestIssue3111_LineageListsAtMost200EdgesWithTheTotal(t *testing.T) {
	c := connect(t)
	store, db := issue1917Store(t)
	ref := issue1920Dataset(t)
	edges := make([]catalog.Edge, 250)
	for i := range edges {
		edges[i] = catalog.Edge{
			Source: ref.String(), Target: fmt.Sprintf("mcp:resource:issue3111-%d", i),
			WriterKind: catalog.WriterManual, WrittenBy: "acceptance", WrittenAt: time.Now(),
		}
	}
	if err := store.AddEdges(context.Background(), edges); err != nil {
		t.Fatalf("AddEdges: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM catalog_lineage WHERE source_ref = $1", ref.String())
	})

	for _, include := range [][]string{{"lineage"}, nil} {
		got := fetch3111(t, c, ref.String(), include...)
		down, _ := got["downstream"].([]any)
		if len(down) != 200 || got["downstream_total"] != float64(250) {
			t.Errorf("include %v: %d edges listed, downstream_total %v; want 200 and 250", include, len(down), got["downstream_total"])
		}
	}
}

func TestIssue3111_ResultingStateCarriesColumnsAndIncidents(t *testing.T) {
	c := connect(t)
	ref := issue1920Dataset(t)
	out := issue1920Apply(t, c, ref.String(), issue1920Change("update_description", "column:amount", "Total in cents."))
	state, _ := out["resulting_state"].(map[string]any)
	cols, _ := state["columns"].(map[string]any)
	amount, _ := cols["amount"].(map[string]any)
	if amount["description"] != "Total in cents." {
		t.Errorf("resulting_state lacks the column written: %v", state)
	}

	out = issue1920Apply(t, c, ref.String(), issue1920Change("flag_quality_issue", "", "amount is null for refunds"))
	state, _ = out["resulting_state"].(map[string]any)
	incidents, _ := state["incidents"].([]any)
	if len(incidents) == 0 || !strings.Contains(fmt.Sprint(incidents), "amount is null for refunds") {
		t.Errorf("resulting_state lacks the incident raised: %v", state)
	}
}
