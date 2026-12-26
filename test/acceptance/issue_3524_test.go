//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3524: the file scanner is tried before it is saved and can be turned
// off with its address kept.
//
// Wire forms: POST /api/v1/admin/settings/file-scan/test takes a JSON object with
// timeout_seconds as a number.

func TestIssue3524_AScannerIsTriedBeforeASave(t *testing.T) {
	const path = "/api/v1/admin/settings/file-scan"
	c := connect(t)
	version := section3502(c, "file-scanner")["version"]
	status, out := c.rest(http.MethodPost, path+"/test", jsonBody(t, map[string]any{"address": "127.0.0.1:1", "timeout_seconds": 2}))
	if status != http.StatusOK || out["answers"] != false {
		t.Errorf("a scanner that does not answer: %d %v", status, out)
	}
	address := asString(asMap(section3502(c, "file-scanner")["settings"])["address"])
	if status, out = c.rest(http.MethodPost, path+"/test", jsonBody(t, map[string]any{"address": address, "timeout_seconds": 10})); status != http.StatusOK || out["answers"] != true {
		t.Errorf("the stack's own scanner at %q: %d %v", address, status, out)
	}
	if now := section3502(c, "file-scanner")["version"]; now != version {
		t.Errorf("a test changed the section: version %v, then %v", version, now)
	}
}
