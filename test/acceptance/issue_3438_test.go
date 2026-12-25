//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #3438: the Dashboard says what was indexed, what failed and why, and
// failed items can be tried again.
//
// Wire forms: the routes take strings in the address and one JSON object. No
// parameter admits a second form. ids and reason are two ways to choose, and sending
// both is refused.

// The index runs only with an embedder, so this runs in the embeddings
// environment (test/acceptance/environments.txt).
func TestIssue3438_ASavedAssetIsIndexed(t *testing.T) {
	c := connect(t)
	name := fmt.Sprintf("acc3438w%d", time.Now().UnixNano())
	saved := c.call("save_asset", map[string]any{"name": name, "content": "# Stores", "content_type": "text/markdown", "description": "Acceptance #3438."})
	id, _ := saved["asset_id"].(string)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	const runs = "/api/v1/admin/index-jobs/runs/list?f.kind=portal-assets&q="
	pollUntil(t, "the asset to be indexed, which needs an embedder", embedWait2508, func() (bool, string) {
		items := rows(t, c.got(runs+name), "items")
		if len(items) == 0 {
			return false, "no run yet"
		}
		return items[0]["result"] == "succeeded" && items[0]["name"] == name, fmt.Sprint(items[0])
	})
	run := rows(t, c.got(runs+name), "items")[0]
	if run["item_id"] != id {
		t.Errorf("the run does not name its item %s: %v", id, run)
	}
	ended := c.got("/api/v1/admin/index-jobs/ended?at=24h")
	if now, _ := ended["now"].(map[string]any); now["indexed"].(float64) < 1 || now["median_ms"] == nil {
		t.Errorf("a run ended, and the numbers say: %v", ended["now"])
	}
	kinds := map[any]bool{}
	out := c.got("/api/v1/admin/index-jobs/overview")
	for _, one := range rows(t, out, "kinds") {
		kinds[one["kind"]] = true
	}
	if service, _ := out["service"].(map[string]any); !kinds["portal-assets"] || service["state"] != "ready" {
		t.Errorf("the overview: %v", out)
	}
}

func TestIssue3438_OnlyWhatFailedIsTriedAgain(t *testing.T) {
	c := connect(t)
	const bulk = "/api/v1/admin/index-jobs/failed/bulk"
	c.got("/api/v1/admin/index-jobs/failed/list?sort=name")
	status, out := c.based(http.MethodPost, bulk, "", map[string]any{"action": "retry", "keys": []string{"portal-assets/no-such-asset"}})
	if status != http.StatusOK || len(rows(t, out, "skipped")) != 1 {
		t.Errorf("trying what did not fail: %d %v", status, out)
	}
	if status, _ := c.based(http.MethodPost, bulk, "", map[string]any{"action": "retry", "keys": []string{"x/y"}, "reason": "too_long"}); status != http.StatusBadRequest {
		t.Errorf("items and a reason: %d", status)
	}
	onlyAdministrators(t, "/api/v1/admin/index-jobs/overview", "/api/v1/admin/index-jobs/failed/list", "/api/v1/admin/index-jobs/runs/list", "/api/v1/admin/index-jobs/ended")
}
