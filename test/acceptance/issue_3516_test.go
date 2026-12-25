//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3516: the buckets of a storage connection can be chosen from, and a
// source address is refused in words.
//
// Wire forms: GET /api/v1/admin/settings/maps/buckets takes connection as a string;
// PUT /api/v1/admin/settings/maps takes a JSON object.

func TestIssue3516_TheBucketsOfAConnection(t *testing.T) {
	const path = "/api/v1/admin/settings/maps"
	c := connect(t)
	if status, out := c.rest(http.MethodGet, path+"/buckets", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("no connection: %d %v", status, out)
	}
	if status, out := c.rest(http.MethodGet, path+"/buckets?connection=no-such-connection", http.NoBody); status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "no-such-connection") {
		t.Errorf("an unknown connection: %d %v", status, out)
	}
	listed := 0
	for _, conn := range rows(t, c.call("list_connections", nil), "connections") {
		if conn["kind"] != "s3" {
			continue
		}
		if status, out := c.rest(http.MethodGet, path+"/buckets?connection="+asString(conn["name"]), http.NoBody); status == http.StatusOK {
			list, _ := out["buckets"].([]any)
			listed += len(list)
		}
	}
	if listed == 0 {
		t.Error("no storage connection lists its buckets")
	}
	current := asMap(section3502(c, "maps")["settings"])
	settings := asMap(current["settings"])
	if settings == nil {
		settings = current
	}
	for _, read := range []string{"resolved_bucket", "updated_by", "updated_at"} {
		delete(settings, read)
	}
	settings["source_url"] = "ftp://files.example.com/planet"
	status, out := c.rest(http.MethodPut, path, jsonBody(t, settings))
	if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "whole address") {
		t.Errorf("an address nothing can be fetched from: %d %v", status, out)
	}
}
