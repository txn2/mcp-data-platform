//go:build integration

package acceptance

import (
	"net/url"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Issue #3342: the list of the tables on all connections.
//
// Wire forms: the list is an address with filters; the aspect a table is found
// by is written as a string and as an array of strings.

// TestIssue3342_TablesAreFoundByWhatIsWrittenOnThem, and those without a
// description can be asked for.
func TestIssue3342_TablesAreFoundByWhatIsWrittenOnThem(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	ref, _ := issue1921Dataset(t)
	if c.tableNamed(ref, "&f.description=nothing") == nil {
		t.Fatal("a table without a description is not listed as one")
	}
	word := nonce("acc3342")
	issue1921Write(t, c, ref.String(), "description", "Orders, "+word+".")
	issue1921Write(t, c, ref.String(), "tags", []any{word})
	if c.tableNamed(ref, "&f.description=nothing") != nil {
		t.Error("a described table is listed as one without a description")
	}
	found := rows(t, c.got(catalogAPI+"/tables/list?q="+word), "items")
	if len(found) != 1 || found[0]["reference"] != ref.String() || found[0]["changed_by"] != devOwnerEmail || number(t, found[0], "columns") != 2 {
		t.Errorf("found by its description: %v", found)
	}
	if c.tableNamed(ref, "&f.tag="+url.QueryEscape(word)) == nil {
		t.Error("the table is not found by its tag")
	}
}

// TestIssue3342_ATableIsFoundByAColumn, and the answer says by which one.
func TestIssue3342_ATableIsFoundByAColumn(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	ref, _ := issue1921Dataset(t)
	column := catalog.ColumnRef(ref, "amount")
	word := nonce("acc3342")
	issue1921Write(t, c, column.String(), "description", "Before "+word+".")
	found := rows(t, c.got(catalogAPI+"/tables/list?q="+word), "items")
	if len(found) != 1 || found[0]["reference"] != ref.String() {
		t.Fatalf("found by the description of a column: %v", found)
	}
	if columns := rows(t, found[0], "found_columns"); len(columns) != 1 || columns[0]["reference"] != column.String() {
		t.Errorf("the column that was found: %v", found[0]["found_columns"])
	}
}
