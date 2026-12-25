//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3367: a new application's name is checked while it is typed,
// and an asset can no longer become a part, through any door. An asset that is
// a part already goes on being released and served.
//
// Wire forms: GET /api/v1/portal/application-name-available takes name as a query
// string; POST .../parts and manage_application add_part take kind and part_id
// (id) as JSON strings; POST .../parts/bulk takes action as a string and ids as an
// array of strings.

// heldAsset3367 makes an asset a part as a platform before v1.200.0 kept it:
// nothing adds one any more.
func heldAsset3367(t *testing.T, app, asset string) {
	t.Helper()
	res, err := platformDB2539(t).ExecContext(t.Context(), `
		INSERT INTO application_parts (application_id, kind, part_id, added_by)
		SELECT id, 'asset', $2, owner_email FROM applications WHERE name = $1 OR id = $1`, app, asset)
	if err != nil {
		t.Fatalf("keeping the asset as a part: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("application %s is not there", app)
	}
}

func asset3367(t *testing.T, c *client) string {
	t.Helper()
	id := asString(c.call("save_asset", map[string]any{
		"name": "acc-3367 " + unique1579(), "content": "<h1>v1</h1>", "content_type": "text/html", "description": "Acceptance #3367.",
	})["asset_id"])
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	return id
}

func TestIssue3367_ANameIsCheckedWhileItIsTyped(t *testing.T) {
	c, admin := connect(t), connect(t)
	app := app2539(t, c, admin, "name3367")
	const path = "/api/v1/portal/application-name-available?name="
	if out := c.got(path + "acc-3367-free-" + unique1579()); out["available"] != true {
		t.Errorf("a free name: %v", out)
	}
	if out := c.got(path + app); out["available"] != false || asString(out["reason"]) == "" {
		t.Errorf("a name in use: %v", out)
	}
	if out := c.got(path + "Not%20A%20Name"); out["available"] != false || asString(out["reason"]) == "" {
		t.Errorf("a name that cannot be one: %v", out)
	}
}

func TestIssue3367_AnAssetCannotBecomeAPart(t *testing.T) {
	c, admin := connect(t), connect(t)
	app, asset := app2539(t, c, admin, "asset3367"), asset3367(t, c)
	refusal := c.applicationRefused(map[string]any{"command": "add_part", "application": app, "kind": "asset", "part_id": asset})
	if !strings.Contains(refusal, "site") {
		t.Errorf("the tool's refusal does not say where pages belong: %s", refusal)
	}
	base := "/api/v1/portal/applications/" + app
	if status, out := c.rest(http.MethodPost, base+"/parts", jsonBody(t, map[string]any{"kind": "asset", "id": asset})); status/100 != 4 {
		t.Errorf("the page's route added an asset: %d %v", status, out)
	}
	status, out := c.rest(http.MethodPost, base+"/parts/bulk", jsonBody(t, map[string]any{"action": "add", "ids": []string{"asset:" + asset}}))
	if status != http.StatusOK || len(rows(t, out, "skipped")) != 1 {
		t.Errorf("several at once: %d %v", status, out)
	}
	if strings.Contains(asJSON(get2539(c, app)), asset) {
		t.Error("the asset is a part")
	}
}

func TestIssue3367_AnAssetThatIsAPartIsStillReleased(t *testing.T) {
	c, admin := connect(t), connect(t)
	app, asset := app2539(t, c, admin, "held3367"), asset3367(t, c)
	heldAsset3367(t, app, asset)
	if !strings.Contains(asJSON(get2539(c, app)), asset) {
		t.Fatal("the asset is not shown with the parts")
	}
	admin.call("manage_application", map[string]any{"command": "release", "application": app})
	c.call("manage_asset", map[string]any{"action": "update", "asset_id": asset, "content": "<h1>v2</h1>"})
	got := endpointRequest(t, c.base, http.MethodGet, "/api/v1/portal/assets/"+asset+"/content", bearer(c.apiKey), "")
	if got.status != http.StatusOK || !strings.Contains(got.body, "v1") {
		t.Errorf("the released version is not what is served: %d %s", got.status, got.body)
	}
	if status, out := c.rest(http.MethodDelete, "/api/v1/portal/applications/"+app+"/parts/asset/"+asset, http.NoBody); status != http.StatusOK {
		t.Errorf("taking it out: %d %v", status, out)
	}
}
