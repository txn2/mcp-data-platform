//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3514: the disks of the file storage are tried before they are saved,
// and the section says how full everything is.
//
// Wire forms: POST /api/v1/admin/settings/storage/check-disks takes a JSON object
// whose volume_urls is an array of strings.

func TestIssue3514_TheDisksAreTriedBeforeASave(t *testing.T) {
	const path = "/api/v1/admin/settings/storage/check-disks"
	c := connect(t)
	facts := facts3502(c, "storage")
	for _, key := range []string{"now", "over", "installed"} {
		if _, ok := facts[key]; !ok {
			t.Errorf("the figures have no %s: %v", key, facts)
		}
	}
	version := section3502(c, "storage")["version"]
	status, out := c.rest(http.MethodPost, path, jsonBody(t, map[string]any{"master_url": "http://127.0.0.1:1", "volume_urls": []string{}}))
	if status != http.StatusOK || out["answers"] != false {
		t.Errorf("a master that does not answer: %d %v", status, out)
	}
	if status, out := c.rest(http.MethodPost, path, jsonBody(t, map[string]any{"master_url": "not an address"})); status != http.StatusBadRequest {
		t.Errorf("what is no address: %d %v", status, out)
	}
	if now := section3502(c, "storage")["version"]; now != version {
		t.Errorf("a check changed the section: version %v, then %v", version, now)
	}
	if status, _ := connectAs(t, devAnalystKey).rest(http.MethodPost, path, jsonBody(t, map[string]any{"master_url": "http://127.0.0.1:1"})); status != http.StatusForbidden {
		t.Errorf("an analyst's check answered %d", status)
	}
}
