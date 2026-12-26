//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3613: the list of all files gives its rows without the counts, and
// the counts without the rows, which together are what the whole list says; and the lists
// that were slow answer. How fast they are with as many rows as a large installation has
// is held by the tests beside each list, on a database with those rows.
//
// Wire forms: GET /api/v1/portal/resources/list takes only as a query string, "rows" or
// "counts"; f.at of GET /api/v1/admin/audit/events/list is a query string.

// file3613 is a small text in a folder of the global library, for the time of the test.
func file3613(t *testing.T, c *client, folder, name string) string {
	t.Helper()
	made := c.call("manage_resource", map[string]any{
		"action": "create", "scope": "global", "path": folder, "filename": strings.ReplaceAll(name, " ", "-") + ".txt", "display_name": name,
		"description": "For the list of files", "content": "a", "content_type": "text/plain",
	})
	id := asString(made["resource_id"])
	if id == "" {
		t.Fatalf("the file %s was not made: %s", name, asJSON(made))
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": "mcp:resource:" + id})
	})
	return id
}

func TestIssue3613_TheRowsOfAllFilesComeWithoutTheCounts(t *testing.T) {
	c := connect(t)
	word := fmt.Sprintf("speed3613x%d", time.Now().UnixNano())
	const list = "/api/v1/portal/resources/list?per_page=2&sort=name&q="
	for i := range 3 {
		file3613(t, c, "speed-3613", fmt.Sprintf("%s %d", word, i))
	}
	whole, rows, counts := c.got(list+word), c.got(list+word+"&only=rows"), c.got(list+word+"&only=counts")
	if asJSON(rows["items"]) != asJSON(whole["items"]) || len(asList(rows["items"])) != 2 {
		t.Errorf("the rows alone are %s, and in the whole list %s", asJSON(rows["items"]), asJSON(whole["items"]))
	}
	if rows["total"] != float64(3) || rows["capped"] != true {
		t.Errorf("one page of rows says there are %v, capped %v", rows["total"], rows["capped"])
	}
	if counts["total"] != float64(3) || counts["all"] != whole["all"] || asJSON(counts["filters"]) != asJSON(whole["filters"]) || len(asList(counts["items"])) != 0 {
		t.Errorf("the counts alone are %s, and in the whole list %s", asJSON(counts), asJSON(whole))
	}
	last := c.got(list + word + "&only=rows&page=2")
	if len(asList(last["items"])) != 1 || last["total"] != float64(3) || last["capped"] == true {
		t.Errorf("the last page is %s", asJSON(last))
	}
	if status, body := c.rest(http.MethodGet, list+word+"&only=names", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a part there is not answers %d: %s", status, body)
	}
}

func TestIssue3613_TheEventsOfADayAreAmongThoseOfAWeek(t *testing.T) {
	c := connect(t)
	c.call("search", map[string]any{"intent": "speed3613", "purpose": "Acceptance #3613: a call for the list of events."})
	const list = "/api/v1/admin/audit/events/list?per_page=200&f.tool=search&f.at="
	pollUntil(t, "the call is in the list of the last 24 hours", 20*time.Second, func() (bool, string) {
		day := c.got(list + "24h")
		return len(asList(day["items"])) > 0, asJSON(day["total"])
	})
	day, week := c.got(list+"24h"), c.got(list+"7d")
	if day["total"].(float64) > week["total"].(float64) {
		t.Errorf("a day has %v events and its week %v", day["total"], week["total"])
	}
	at := asList(day["filters"].(map[string]any)["at"])
	if !slices.ContainsFunc(at, func(v map[string]any) bool { return v["value"] == "24h" && v["count"].(float64) > 0 }) {
		t.Errorf("the time filter counts %s", asJSON(at))
	}
}
