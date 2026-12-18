//go:build integration

package acceptance

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"

	"github.com/txn2/mcp-data-platform/internal/tableparquet"
)

// Issue #3173: a Parquet file storing unsigned 32- or 64-bit integers, which
// the query engine reads back wrongly, registers through a converted copy
// written beside the resource, with each such column widened (UINT32 to
// BIGINT, UINT64 to DECIMAL(20,0)), made again for each new version of the
// file. A file with no such column is read as it is, with no copy.
//
// Wire forms: manage_table register with `reference`, `connection` and
// `table_name` as JSON strings, and list with `reference` as one (the only
// form each admits); manage_resource create and replace_content with the file
// in `content_base64`, the only form that carries a binary file; the table's
// page is read from GET /api/v1/tables/{regID}, which takes no body.

// issue3173Row is the ticket's file, with the 64-bit column beside it.
type issue3173Row struct {
	Package string `parquet:"package"`
	Day     int32  `parquet:"day,date"`
	Count   uint32 `parquet:"count"`
	Bytes   uint64 `parquet:"bytes"`
}

func issue3173File[T any](t *testing.T, rows []T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := parquet.NewGenericWriter[T](&buf)
	if _, err := w.Write(rows); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// issue3173Text reads one column of a table as text, ordered by another, so a
// number past what JSON carries exactly is compared as it was written.
func issue3173Text(t *testing.T, c *client, table, column, by string) string {
	t.Helper()
	got := c.call("trino_query", map[string]any{
		"connection": scratchResourceConnection, "purpose": "Acceptance for #3173: unsigned Parquet columns.",
		"sql": fmt.Sprintf("SELECT array_join(array_agg(CAST(%s AS VARCHAR) ORDER BY %s), ',') AS v FROM %s", column, by, table),
	})
	rows, _ := got["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("the query returned %d rows: %v", len(rows), got)
	}
	row, _ := rows[0].(map[string]any)
	v, _ := row["v"].(string)
	return v
}

// TestIssue3173_UnsignedColumnsReadBackExactly: the ticket's file registers,
// the largest value of each width reads back, a new version replaces the copy
// and the table reads it, and the table's page says which copy and why.
func TestIssue3173_UnsignedColumnsReadBackExactly(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	ref := issue1833Upload(t, c, "downloads-"+stamp+".parquet", tableparquet.ContentType, issue3173File(t, []issue3173Row{
		{"acme", 20_000, math.MaxUint32, math.MaxUint64}, {"beta", 20_001, 7, 9},
	}), "content_base64")
	answer := issue3147Register(t, c, ref, "acc_3173_"+stamp)
	rid, _ := answer["registration_id"].(string)
	reg := issue3147Await(t, c, ref, rid)
	if reg["converted"] != true {
		t.Fatalf("the table does not read a converted copy: %v", reg)
	}
	issue1833WantTypes(t, reg, []string{"package VARCHAR", "day DATE", "count BIGINT", "bytes DECIMAL(20,0)"})
	table, _ := reg["query_table"].(string)
	for column, want := range map[string]string{
		"count": "4294967295,7", "bytes": "18446744073709551615,9", "package": "acme,beta", "day": "2024-10-04,2024-10-05",
	} {
		if got := issue3173Text(t, c, table, column, "package"); got != want {
			t.Errorf("%s reads back %s, want %s", column, got, want)
		}
	}

	status, page := c.rest(http.MethodGet, "/api/v1/tables/"+rid, http.NoBody)
	if status != http.StatusOK || page["converted"] != true {
		t.Fatalf("the table's page answers %d %v", status, page)
	}
	why, _ := page["converted_because"].(string)
	for _, want := range []string{"`count` and `bytes`", "unsigned integers", "`BIGINT` and `DECIMAL(20,0)`"} {
		if !strings.Contains(why, want) {
			t.Errorf("the table's page does not say %q of its copy: %q", want, why)
		}
	}
	first, _ := page["location"].(string)
	if !strings.Contains(first, "/_tables/"+rid+"/") {
		t.Errorf("the copy is not in the registration's own directory beside the file: %s", first)
	}

	c.call("manage_resource", map[string]any{
		"action": "replace_content", "reference": ref,
		"content_base64": base64.StdEncoding.EncodeToString(issue3173File(t, []issue3173Row{
			{"acme", 20_002, math.MaxUint32 - 1, math.MaxUint64 - 1},
		})),
	})
	issue3147Await(t, c, ref, rid)
	if got := issue3173Text(t, c, table, "count", "package"); got != "4294967294" {
		t.Errorf("after the new version count reads %s", got)
	}
	if got := issue3173Text(t, c, table, "bytes", "package"); got != "18446744073709551614" {
		t.Errorf("after the new version bytes reads %s", got)
	}
	if _, page = c.rest(http.MethodGet, "/api/v1/tables/"+rid, http.NoBody); page["location"] == first {
		t.Errorf("the table still reads the copy of the version before: %v", page["location"])
	}
}

// TestIssue3173_AFilePyArrowWroteReadsBack: the file another writer makes, the
// one #1833 refused, registers and reads back.
func TestIssue3173_AFilePyArrowWroteReadsBack(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	ref := issue1833Upload(t, c, "acc-3173-arrow-"+stamp+".parquet", tableparquet.ContentType,
		issue1833Fixture(t, "uint32"), "content_base64")
	answer := issue3147Register(t, c, ref, "acc_3173_arrow_"+stamp)
	rid, _ := answer["registration_id"].(string)
	table, _ := issue3147Await(t, c, ref, rid)["query_table"].(string)
	if got := issue3173Text(t, c, table, "big", "id"); got != "4294967295" {
		t.Errorf("big reads back %s, want 4294967295", got)
	}
}

// TestIssue3173_AFileWithNoUnsignedColumnIsReadAsItIs: it registers at once
// over the file, with no copy and nothing said of one.
func TestIssue3173_AFileWithNoUnsignedColumnIsReadAsItIs(t *testing.T) {
	type signed struct {
		Package string `parquet:"package"`
		Count   int64  `parquet:"count"`
	}
	c := connect(t)
	stamp := issue1833Stamp()
	ref := issue1833Upload(t, c, "acc-3173-signed-"+stamp+".parquet", tableparquet.ContentType,
		issue3173File(t, []signed{{"acme", math.MaxUint32}}), "content_base64")
	reg := issue1833Register(t, c, ref, scratchResourceConnection, "acc_3173_signed_"+stamp)
	if reg["converted"] == true || reg["state"] != nil || reg["converted_because"] != nil {
		t.Errorf("a file with nothing to widen was converted: %v", reg)
	}
	_, page := c.rest(http.MethodGet, fmt.Sprintf("/api/v1/tables/%v", reg["registration_id"]), http.NoBody)
	if loc, _ := page["location"].(string); loc == "" || strings.Contains(loc, "_tables") {
		t.Errorf("the table does not read the file where it is: %q", loc)
	}
	table, _ := reg["query_table"].(string)
	if got := issue3173Text(t, c, table, "count", "package"); got != "4294967295" {
		t.Errorf("count reads back %s", got)
	}
}

// TestIssue3173_AHostileFileIsRefusedInBounds: a footer naming a column at any
// length is refused without repeating it all, and a file whose pages are not
// what its footer says fails its conversion, saying so in as few words, and
// leaves no table.
func TestIssue3173_AHostileFileIsRefusedInBounds(t *testing.T) {
	const most = 2000
	c := connect(t)
	stamp := issue1833Stamp()

	long := strings.Repeat("x", 200_000)
	var buf bytes.Buffer
	w := parquet.NewWriter(&buf, parquet.NewSchema("row", parquet.Group{long: parquet.UUID()}))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	ref := issue1833Upload(t, c, "acc-3173-long-"+stamp+".parquet", tableparquet.ContentType, buf.Bytes(), "content_base64")
	res, text, err := c.callRaw("manage_table", map[string]any{
		"action": "register", "reference": ref, "connection": scratchResourceConnection, "table_name": "acc_3173_long_" + stamp,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || len(text) > most {
		t.Errorf("the register answered %d characters (refused: %v)", len(text), res.IsError)
	}

	torn := issue3173File(t, []issue3173Row{{"acme", 1, 2, 3}, {"beta", 2, 3, 4}})
	for i := 4; i < len(torn)/4; i++ {
		torn[i] = 0xff
	}
	ref = issue1833Upload(t, c, "acc-3173-torn-"+stamp+".parquet", tableparquet.ContentType, torn, "content_base64")
	answer := issue3147Register(t, c, ref, "acc_3173_torn_"+stamp)
	rid, _ := answer["registration_id"].(string)
	deadline := time.Now().Add(2 * time.Minute)
	reg := issue3147Listed(t, c, ref, rid)
	for reg["state"] == "converting" && time.Now().Before(deadline) {
		time.Sleep(time.Second)
		reg = issue3147Listed(t, c, ref, rid)
	}
	why, _ := reg["conversion"].(string)
	if reg["state"] != "failed" || why == "" || len(why) > most {
		t.Errorf("the torn file's conversion answers %v %q", reg["state"], why)
	}
	if reg["sample_sql"] != nil && reg["sample_sql"] != "" {
		t.Errorf("a table that was never made has a sample: %v", reg["sample_sql"])
	}
}
