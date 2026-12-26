//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3525: an administrator can ask whether an address is refused, and by
// which rule.
//
// Wire forms: POST /api/v1/admin/settings/refused-addresses/check takes {"address"}
// as a host name, an IP address and a web address.

func TestIssue3525_WhichRuleRefusesAnAddress(t *testing.T) {
	const path = "/api/v1/admin/settings/refused-addresses/check"
	c := connect(t)
	for address, reason := range map[string]string{
		"203.0.113.9": "denied", "10.4.0.9": "private", "https://169.254.1.1/x": "link_local", "localhost": "",
	} {
		status, out := c.rest(http.MethodPost, path, jsonBody(t, map[string]any{"address": address}))
		if status != http.StatusOK || out["refused"] != true || asString(out["says"]) == "" || (reason != "" && out["reason"] != reason) {
			t.Errorf("%s: %d %v, want it refused as %q", address, status, out, reason)
		}
	}
	if status, out := connectAs(t, devAnalystKey).rest(http.MethodPost, path, jsonBody(t, map[string]any{"address": "example.com"})); status != http.StatusForbidden {
		t.Errorf("an analyst's lookup answered %d %v", status, out)
	}
	facts := facts3502(c, "refused-addresses")
	if len(rows(t, facts, "denied")) == 0 || len(rows(t, facts, "always")) == 0 {
		t.Errorf("the rules in force: %v", facts)
	}
}
