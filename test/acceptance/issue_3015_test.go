//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3015: a response that is a list of batches whose first
// batch alone is past the inline budget, as a short query to a batch API
// answers ([{"results": [...], "fieldMask": "..."}]), is cut inside that
// batch's largest list on whole elements: the body stays parsed JSON, the
// batch's other fields are kept, body_items counts the inner list, and the
// export is still offered.
//
// Wire forms: api_invoke_endpoint takes connection, method and path as JSON
// strings; the batch upstream is called with GET, which carries no body.

// rows3015 is the number of rows the first batch holds: about 3 MB, well
// past any inline budget.
const rows3015 = 30000

// upstream3015 answers /batch with one batch holding every row and
// /batches with that batch followed by three small ones.
func upstream3015(t *testing.T) string {
	t.Helper()
	rows := make([]map[string]any, rows3015)
	for i := range rows {
		rows[i] = map[string]any{"id": i, "name": fmt.Sprintf("record-%06d", i), "note": strings.Repeat("n", 64)}
	}
	first := map[string]any{"results": rows, "fieldMask": "id,name,note", "page": map[string]any{"number": 1}}
	answer := func(v any) http.HandlerFunc {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(raw)
		}
	}
	small := map[string]any{"results": rows[:1], "fieldMask": "id"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /batch", answer([]any{first}))
	mux.HandleFunc("GET /batches", answer([]any{first, small, small, small}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

// connection3015 registers an api connection with no catalog over the
// batch upstream.
func connection3015(t *testing.T, c *client) string {
	t.Helper()
	conn := fmt.Sprintf("acc-3015-%d", time.Now().UnixNano())
	cfg := fixtureConnectionConfig(conn, "")
	cfg["base_url"] = upstream3015(t)
	route := "/api/v1/admin/connection-instances/api/" + conn
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3015"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return conn
}

// assertCutInside asserts the response is cut inside its first batch and
// returns the hint.
func assertCutInside(t *testing.T, out map[string]any, path string) string {
	t.Helper()
	shown := assertInnerBatch(t, out["body"])
	items, _ := out["body_items"].(map[string]any)
	if items["shown"] != float64(shown) || items["total"] != float64(rows3015) {
		t.Errorf("body_items = %v; want %d of %d", items, shown, rows3015)
	}
	if out["body_truncated"] != true {
		t.Errorf("body_truncated = %v; want true", out["body_truncated"])
	}
	if args, _ := out["export_arguments"].(map[string]any); args["path"] != path {
		t.Errorf("export_arguments = %v; want the same call", out["export_arguments"])
	}
	hint, _ := out["hint"].(string)
	if !strings.Contains(hint, `"results"`) || !strings.Contains(hint, fmt.Sprint(rows3015)) {
		t.Errorf("hint = %q; want the inner list named with its count", hint)
	}
	return hint
}

// assertInnerBatch asserts a body is parsed JSON holding one batch whose
// rows are cut on whole rows from the start and whose other fields are
// whole, and returns the number of rows kept.
func assertInnerBatch(t *testing.T, body any) int {
	t.Helper()
	batches, ok := body.([]any)
	if !ok || len(batches) != 1 {
		t.Fatalf("body is %T; want a list of one batch, parsed: %.300v", body, body)
	}
	batch, _ := batches[0].(map[string]any)
	rows, _ := batch["results"].([]any)
	if len(rows) == 0 || len(rows) >= rows3015 {
		t.Fatalf("results holds %d rows; want some of %d", len(rows), rows3015)
	}
	if row, _ := rows[0].(map[string]any); row["name"] != "record-000000" {
		t.Errorf("the first row is %v; want whole rows from the start", rows[0])
	}
	if batch["fieldMask"] != "id,name,note" || batch["page"] == nil {
		t.Errorf("the batch's other fields are %v; want fieldMask and page kept", batch)
	}
	return len(rows)
}

func invoke3015(c *client, conn, path string) map[string]any {
	return c.call("api_invoke_endpoint", map[string]any{
		"connection": conn, "method": "GET", "path": path,
		"purpose": "Acceptance #3015: a batch response past the inline budget.",
	})
}

func TestIssue3015_OneBatchIsCutInsideItsList(t *testing.T) {
	c := connect(t)
	conn := connection3015(t, c)
	assertCutInside(t, invoke3015(c, conn, "/batch"), "/batch")
}

func TestIssue3015_TheFirstOfSeveralBatchesIsCutInside(t *testing.T) {
	c := connect(t)
	conn := connection3015(t, c)
	if hint := assertCutInside(t, invoke3015(c, conn, "/batches"), "/batches"); !strings.Contains(hint, "other 3 items") {
		t.Errorf("hint = %q; want it to say the other 3 batches are left out", hint)
	}
}
