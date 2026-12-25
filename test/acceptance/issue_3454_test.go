//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #3454: the scans that fill the catalog, and their settings.
//
// Wire forms: a scan of one connection is asked for with an object of strings
// or with no body, and both are sent; the settings take a string and an array.

// TestIssue3454_AnAdministratorScansOneConnection and reads what it found.
func TestIssue3454_AnAdministratorScansOneConnection(t *testing.T) {
	c := connectFor(t, 2*scanTimeout+time.Minute)
	onlyAdministrators(t, "/api/v1/admin/catalog/scans/list", "/api/v1/admin/catalog/settings")
	scan1918(t, c) // asks for all, with no body
	asked := time.Now()
	c.does(http.StatusAccepted, http.MethodPost, "/api/v1/admin/catalog/scans", "", map[string]any{"connection_kind": "trino", "connection": conn1918})
	pollUntil(t, "the scan of one connection", scanTimeout, func() (bool, string) {
		row := named(rows(t, c.got("/api/v1/admin/catalog/scans/list?per_page=200&f.kind=trino"), "items"), "connection", conn1918)
		if row == nil {
			return false, "it is not in the list"
		}
		at, err := time.Parse(time.RFC3339Nano, asString(row["finished_at"]))
		return err == nil && at.After(asked) && row["result"] != "failed", asJSON(row)
	})
	if status, body := c.restText("/api/v1/admin/catalog/scans/list/export?f.kind=trino"); status != http.StatusOK || !strings.Contains(body, conn1918) {
		t.Errorf("the download of the list answers %d: %s", status, body)
	}
	c.does(http.StatusNotFound, http.MethodPost, "/api/v1/admin/catalog/scans", "", map[string]any{"connection_kind": "trino", "connection": "not-a-connection"})
}

// TestIssue3454_TwoAdministratorsWhoSaveTheSettingsNoticeEachOther.
func TestIssue3454_TwoAdministratorsWhoSaveTheSettingsNoticeEachOther(t *testing.T) {
	c, path := connect(t), "/api/v1/admin/catalog/settings"
	was := c.got(path)
	body := map[string]any{"scan_interval": "7h0m0s", "exclusions": was["exclusions"]}
	saved := c.does(http.StatusOK, http.MethodPut, path, asString(was["version"]), body)
	t.Cleanup(func() {
		c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"scan_interval": was["scan_interval"], "exclusions": was["exclusions"]}))
	})
	if saved["version"] == was["version"] || saved["next_at"] == nil {
		t.Errorf("after saving: %v", saved)
	}
	if out := c.does(http.StatusConflict, http.MethodPut, path, asString(was["version"]), body); out["changed_by"] == nil {
		t.Errorf("the refusal does not say who saved first: %v", out)
	}
	c.does(http.StatusBadRequest, http.MethodPut, path, "", map[string]any{"scan_interval": "1m", "exclusions": was["exclusions"]})
}
