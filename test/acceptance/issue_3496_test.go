//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3496: a database source's page says what it reads and how
// many rows wait.
//
// Wire forms: the page takes a path; the source is saved with one JSON object.
// No parameter admits a second form.

func TestIssue3496_ADatabaseSourcesPage(t *testing.T) {
	c := connect(t)
	schema := outbox2408(t, c)
	name := issue1870Name("acc3496")
	pg := map[string]any{"connection": conn2404, "mode": "outbox", "table": schema + ".outbox", "poll_seconds": 300}
	issue1870Create(t, c, map[string]any{"name": name, "connection": issue1870Conn, "config": map[string]any{"input": "postgres", "postgres": pg}})
	path := adminWebhooks + "sources/" + name
	if status, out := c.rest(http.MethodPut, path+"/enabled", jsonBody(t, map[string]any{"enabled": false})); status != http.StatusOK {
		t.Fatalf("turning it off: %d %v", status, out)
	}
	waitFor(t, "no replica reading it", func() (bool, string) {
		state := asMap(c.got(path)["postgres"])
		return state["replica"] == "" || state["replica"] == nil, asJSONString(t, state)
	})
	targetPSQL(t, "INSERT INTO "+schema+".orders VALUES (1, 1.00), (2, 2.00)")
	page := c.got(path + "/page")
	if page["kind"] != "postgres" || !containsAny(asJSONString(t, page["what"]), schema+".outbox") {
		t.Errorf("what it reads: %v", page)
	}
	if waiting := asMap(page["waiting"]); waiting["rows"] != float64(2) || waiting["oldest"] == nil {
		t.Errorf("the rows that wait: %v", page)
	}
}
