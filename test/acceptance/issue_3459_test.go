//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Issue #3459: the knowledge of a vendor: an address that can be typed wrong,
// and an update that is decided once.
//
// Wire forms: hold is a boolean, refresh_interval_seconds a number, url and
// change are strings. No parameter admits a second form.

// TestIssue3459_AnUpdateIsDecidedOnce: the page of a second administrator says
// who decided.
func TestIssue3459_AnUpdateIsDecidedOnce(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-3459", true)
	v.setTrust(v.trusted, true)
	v.importNow("held")
	change := asString(under(v.view(), "pending", "id"))
	if change == "" {
		t.Fatalf("no update waits: %v", v.view())
	}
	admin.does(http.StatusOK, http.MethodPost, v.path("/accept?change="+change), "", nil)
	second := admin.does(http.StatusConflict, http.MethodPost, v.path("/discard?change="+change), "", nil)
	if second["type"] != "urn:mcp-data-platform:problem:changed-since" || asString(second["changed_by"]) == "" {
		t.Errorf("the second decision: %v", second)
	}
	if v.view()["pending"] != nil {
		t.Error("the update still waits")
	}
}

// TestIssue3459_TheSettingsSayWhatIsWrongWithAnAddress and an old page does not
// replace newer settings.
func TestIssue3459_TheSettingsSayWhatIsWrongWithAnAddress(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-3459s", true)
	settings := func(address string) map[string]any {
		return map[string]any{"url": address, "hold": true, "refresh_interval_seconds": 0}
	}
	for address, words := range map[string]string{
		"kb.vendor.example/kb.zip":                 "Type a full address that starts with https://",
		"https://me:secret@kb.vendor.example/a.gz": "without a name and a password",
	} {
		says(t, admin.does(http.StatusBadRequest, http.MethodPut, v.path(""), "", settings(address)), words)
	}
	opened := asString(v.view()["revision"])
	admin.does(http.StatusOK, http.MethodPut, v.path(""), opened, map[string]any{"hold": false, "refresh_interval_seconds": 0})
	admin.does(http.StatusConflict, http.MethodPut, v.path(""), opened, map[string]any{"hold": true, "refresh_interval_seconds": 0})
	if v.view()["hold"] != false {
		t.Error("the refused save changed the settings")
	}
}
