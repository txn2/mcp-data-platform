//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Issue #3529: the page behind the link of one shared asset says what it is
// and who shared it by name, never by address, and is readable before its
// script runs. A link that ended is told apart from one that never was, to
// somebody who holds the real one. Seen by whoever opens the link.
//
// Wire forms: manage_asset takes strings; the page is a GET. No parameter
// touched admits a second form.

// sharedData3529 is what the page hands its script.
func sharedData3529(t *testing.T, page string) map[string]any {
	t.Helper()
	out := map[string]any{}
	raw := between2517(page, `<script type="application/json" id="shared-data">`, "</script>")
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("the shared page hands over no data: %v\n%.600s", err, page)
	}
	return out
}

func TestIssue3529_ASharedAssetSaysWhatItIsAndNamesNoAddress(t *testing.T) {
	c := connect(t)
	id := saveAsset2502(t, c, "Acceptance 3529 <b>totals</b>", "text/markdown", "# Quarterly totals", map[string]any{"description": "Totals per quarter"})
	link := issue2501PublicShare(t, c, id)
	status, header, page := page3289(t, baseURL()+link, "")
	if status != http.StatusOK {
		t.Fatalf("the shared page: %d", status)
	}
	if !strings.Contains(page, "<h1>Acceptance 3529 &lt;b&gt;totals&lt;/b&gt;</h1>") || !strings.Contains(page, "Totals per quarter") {
		t.Errorf("the page does not say what it is before its script runs:\n%.900s", page)
	}
	data := sharedData3529(t, page)
	file, _ := data["file"].(map[string]any)
	if data["kind"] != "asset" || file["contentType"] != "text/markdown" || !strings.Contains(asString(file["content"]), "Quarterly totals") || data["until"] == nil {
		t.Errorf("the page hands over %v", data)
	}
	if strings.Contains(page, "@example.com") || strings.Contains(page, id) {
		t.Error("the page holds an address or the asset's own id")
	}
	if policy := header.Get("Content-Security-Policy"); !strings.Contains(policy, "script-src") || strings.Contains(policy, "script-src *") {
		t.Errorf("the page's policy is %q", policy)
	}
}

func TestIssue3529_AWithdrawnLinkIsToldApartFromOneThatNeverWas(t *testing.T) {
	c := connect(t)
	id := saveAsset2502(t, c, "Acceptance 3529 gone", "text/markdown", "# Kept out", nil)
	status, out := c.rest(http.MethodPost, "/api/v1/portal/assets/"+id+"/shares", jsonBody(t, map[string]any{"access_mode": "public", "expires_in": "1h"}))
	share, _ := out["share"].(map[string]any)
	_, path, ok := strings.Cut(asString(out["share_url"]), "/portal/")
	if status != http.StatusCreated || !ok {
		t.Fatalf("sharing: %d %v", status, out)
	}
	if status, out := c.rest(http.MethodDelete, "/api/v1/portal/shares/"+asString(share["id"]), nil); status >= http.StatusBadRequest {
		t.Fatalf("ending the share: %d %v", status, out)
	}

	status, _, page := page3289(t, baseURL()+"/portal/"+path, "")
	oneCard(t, "the withdrawn link", page)
	if status != http.StatusGone || !strings.Contains(page, "This link does not work any more") || strings.Contains(page, "Acceptance 3529 gone") || strings.Contains(page, "@example.com") {
		t.Errorf("a withdrawn link: %d\n%.900s", status, page)
	}
	status, _, page = page3289(t, baseURL()+"/portal/view/acc-3529-never", "")
	oneCard(t, "a link that never was", page)
	if status != http.StatusNotFound || !strings.Contains(page, "This link does not open anything") {
		t.Errorf("a link that never was: %d\n%.900s", status, page)
	}
}
