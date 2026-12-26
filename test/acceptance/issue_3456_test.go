//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3456: bringing over a catalog from DataHub.
//
// Wire forms: the import is asked for with strings; no parameter admits a
// second form. The dev stack has no DataHub, so an import that succeeds runs in
// the real-database tests of catalogimport, and these criteria are what an
// administrator is told before one starts.

// TestIssue3456_AWrongAddressIsSaidBeforeAnythingStarts, the token is in no
// answer, and no import is kept.
func TestIssue3456_AWrongAddressIsSaidBeforeAnythingStarts(t *testing.T) {
	c, path := connect(t), "/api/v1/admin/catalog/imports"
	onlyAdministrators(t, path+"/list")
	before := number(t, c.got(path+"/list"), "all")
	token := nonce("secret-token-")
	for address, words := range map[string]string{
		"datahub":                         "Enter a full address that starts with https:// or http://.",
		"https://a:b@datahub.example.com": "Enter the address without a username and password.",
		"https://datahub.invalid":         "DataHub could not be reached at this address.",
	} {
		out := c.does(http.StatusBadRequest, http.MethodPost, path, "", map[string]any{"url": address, "token": token})
		says(t, out, words)
		if strings.Contains(asString(out["detail"]), token) {
			t.Errorf("the refusal repeats the token: %v", out)
		}
	}
	says(t, c.does(http.StatusBadRequest, http.MethodPost, path, "", map[string]any{"url": "https://datahub.example.com"}), "Enter a token.")
	if after := number(t, c.got(path+"/list"), "all"); after != before {
		t.Errorf("%v imports are kept, %v before", after, before)
	}
}
