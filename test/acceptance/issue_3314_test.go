//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Acceptance for #3314: a call something was made from waits for review, is
// declined with a note or published, each is taken back, and a reviewer who was
// second learns who was first. The person whose call it is cannot take back
// what an administrator decided.
//
// Wire forms: POST .../promote and .../reject take note as a string; .../put-back
// and .../unpublish take no body.

// madeFrom3314 saves an asset as c that names c's call id as its source, which
// is what makes a call wait for review.
func madeFrom3314(t *testing.T, c *client, id string) {
	t.Helper()
	reference := asString(c.got("/api/v1/portal/calls/" + id + "/page")["reference"])
	saved := c.call("save_asset", map[string]any{
		"name": endpointName("acc-3314"), "content_type": "text/html", "content": "<p>acc-3314</p>",
		"description": "Acceptance #3314.", "sources": []any{reference},
	})
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": saved["asset_id"]})
	})
}

func TestIssue3314_ACallIsReviewedAndTheReviewTakenBack(t *testing.T) {
	admin, c := connect(t), connectAs(t, devOwnerAPIKey)
	id := asString(call3313(t, c, endpointName("acc3314"))["id"])
	madeFrom3314(t, c, id)
	path := "/api/v1/admin/calls/" + id
	waitFor(t, "the call to wait for review", func() (bool, string) {
		page := admin.got(path + "/page")
		return page["review"] == "waiting" && number2588(asMap(page["queue"])["total"]) > 0, fmt.Sprint(page)
	})
	send := func(action string, body map[string]any) (int, map[string]any) {
		return admin.rest(http.MethodPost, path+"/"+action, jsonBody(t, body))
	}
	if status, out := send("reject", map[string]any{"note": "A one-time question."}); status != http.StatusOK {
		t.Fatalf("declining: %d %v", status, out)
	}
	if status, out := send("reject", map[string]any{"note": "Again."}); status != http.StatusConflict || asString(out["decided_by"]) == "" || out["review"] != "declined" {
		t.Errorf("declining it again: %d %v", status, out)
	}
	own := "/api/v1/portal/calls/" + id
	if c.got(own + "/page")["can_take_back"] != false {
		t.Error("the person whose call it is may take back what an administrator decided")
	}
	if status, out := c.rest(http.MethodPost, own+"/put-back", nil); status != http.StatusForbidden || admin.got(path + "/page")["review"] != "declined" {
		t.Errorf("its person takes an administrator's decline back: %d %v", status, out)
	}
	if status, out := send("put-back", nil); status != http.StatusOK || admin.got(path + "/page")["review"] != "waiting" {
		t.Fatalf("putting it back: %d %v", status, out)
	}
	if status, out := send("promote", map[string]any{"note": ""}); status != http.StatusOK || admin.got(path + "/page")["review"] != "published" {
		t.Fatalf("publishing: %d %v", status, out)
	}
	if status, out := send("unpublish", nil); status != http.StatusOK || admin.got(path + "/page")["review"] != "waiting" {
		t.Errorf("taking it out of the catalog: %d %v", status, out)
	}
}
