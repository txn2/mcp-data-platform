//go:build integration

package acceptance

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// Acceptance for #2952: an Excel workbook is read by its sheets: fetch lists
// the sheets and reads one from a row, the content routes answer ?sheets=
// with a page of one sheet, and search finds a word that is only in a cell.
//
// Wire forms: fetch takes reference and sheet as strings and row as a JSON
// number, each left out in one call and sent in another; POST
// /api/v1/resources takes multipart fields scope, path, display_name and
// description with a file part; GET /api/v1/resources/{id}/content takes
// sheets, sheet, row and rows in the query.

const xlsxType2952 = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// workbook2952 is a workbook of a Summary sheet naming word and an Orders
// sheet of 600 rows.
func workbook2952(t *testing.T, word string) []byte {
	t.Helper()
	f := excelize.NewFile()
	if err := f.SetSheetName("Sheet1", "Summary"); err != nil {
		t.Fatal(err)
	}
	_ = f.SetSheetRow("Summary", "A1", &[]any{"Region", "Note"})
	_ = f.SetSheetRow("Summary", "A2", &[]any{"West", "Launch codename " + word})
	if _, err := f.NewSheet("Orders"); err != nil {
		t.Fatal(err)
	}
	_ = f.SetSheetRow("Orders", "A1", &[]any{"Order", "Units"})
	for r := 2; r <= 600; r++ {
		_ = f.SetSheetRow("Orders", fmt.Sprintf("A%d", r), &[]any{fmt.Sprintf("order-%d", r), r})
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// upload2952 files the workbook in Global and returns its id.
func upload2952(t *testing.T, c *client, stamp string, body []byte) string {
	t.Helper()
	status, out := issue2111Upload(t, c, "plan-"+stamp+".xlsx", xlsxType2952, body, map[string]string{
		"scope": "global", "path": "acc-2952", "display_name": "Workbook " + stamp, "description": "Acceptance #2952: a workbook read by its sheets.",
	})
	if status != http.StatusCreated {
		t.Fatalf("uploading the workbook answered %d %v", status, out)
	}
	id, _ := out["id"].(string)
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": "mcp:resource:" + id, "force": true})
	})
	return id
}

// fetched2952 is fetch's document body for args, or its refusal.
func fetched2952(t *testing.T, c *client, args map[string]any) (body, refusal string) {
	t.Helper()
	args["purpose"] = "Checking that a workbook is read by its sheets for issue 2952."
	res, text, err := c.callRaw("fetch", args)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		return "", text
	}
	return text, ""
}

func TestIssue2952_FetchReadsAWorkbookBySheetAndRow(t *testing.T) {
	c := connect(t)
	stamp := issue2111Stamp()
	ref := "mcp:resource:" + upload2952(t, c, stamp, workbook2952(t, "heron"+stamp))

	whole, refusal := fetched2952(t, c, map[string]any{"reference": ref})
	if refusal != "" {
		t.Fatalf("fetch of the workbook: %s", refusal)
	}
	for _, want := range []string{"Summary", "Orders", "600", "heron" + stamp, "order-2"} {
		if !strings.Contains(whole, want) {
			t.Errorf("the whole workbook does not show %q", want)
		}
	}
	if strings.Contains(whole, "xl/worksheets") || strings.Contains(whole, "sharedStrings") {
		t.Errorf("the workbook is read as its XML parts")
	}

	from, refusal := fetched2952(t, c, map[string]any{"reference": ref, "sheet": "Orders", "row": 550})
	if refusal != "" {
		t.Fatalf("fetch of Orders from row 550: %s", refusal)
	}
	if !strings.Contains(from, "order-550") || strings.Contains(from, "order-549") || strings.Contains(from, "heron"+stamp) {
		t.Errorf("Orders from row 550 is not that sheet from that row")
	}

	if _, refusal := fetched2952(t, c, map[string]any{"reference": ref, "sheet": "Nope"}); !strings.Contains(refusal, "Summary") || !strings.Contains(refusal, "Orders") {
		t.Errorf("an unknown sheet is not refused naming the sheets: %q", refusal)
	}
	if _, refusal := fetched2952(t, c, map[string]any{"reference": ref, "row": 4}); !strings.Contains(refusal, "give sheet with it") {
		t.Errorf("row without sheet: %q", refusal)
	}
}

func TestIssue2952_TheContentRouteAnswersAPageOfASheet(t *testing.T) {
	c := connect(t)
	stamp := issue2111Stamp()
	id := upload2952(t, c, stamp, workbook2952(t, "heron"+stamp))
	base := "/api/v1/resources/" + id + "/content?sheets=1"

	status, got := c.rest(http.MethodGet, base, nil)
	if status != http.StatusOK {
		t.Fatalf("GET ?sheets=1: %d %v", status, got)
	}
	if sheets, _ := got["sheets"].([]any); len(sheets) != 2 {
		t.Errorf("sheets = %v", got["sheets"])
	}
	status, got = c.rest(http.MethodGet, base+"&sheet=Orders&row=101&rows=50", nil)
	page, _ := got["page"].(map[string]any)
	rows, _ := page["rows"].([]any)
	if status != http.StatusOK || page["sheet"] != "Orders" || len(rows) != 50 || page["has_more"] != true || page["next"] != float64(151) {
		t.Errorf("a page of Orders from 101: %d %v", status, page)
	}
	if status, got = c.rest(http.MethodGet, base+"&sheet="+url.QueryEscape("No such"), nil); status != http.StatusNotFound || !strings.Contains(text2892(got["sheets"]), "Orders") {
		t.Errorf("an unknown sheet: %d %v", status, got)
	}
	// Without the parameter, the file itself.
	status, raw := c.restText("/api/v1/resources/" + id + "/content")
	if status != http.StatusOK || !strings.HasPrefix(raw, "PK") {
		t.Errorf("the plain content route did not serve the workbook: %d", status)
	}
}

// TestIssue2952_SearchFindsAWordInACell runs in the embeddings environment,
// where the index reads file contents.
func TestIssue2952_SearchFindsAWordInACell(t *testing.T) {
	c := connectFor(t, 10*time.Minute)
	stamp := issue2111Stamp()
	word := fmt.Sprintf("kestrelcode%07s", stamp[len(stamp)-7:])
	id := upload2952(t, c, stamp, workbook2952(t, word))
	issue2111AwaitSearch(t, c, word, func(s string) bool { return strings.Contains(s, id) })
}
