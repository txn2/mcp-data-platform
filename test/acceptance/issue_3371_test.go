//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3371: what preparing for environments shows is what it saves; a
// file changed since is not overwritten.
//
// Wire forms: GET and POST /api/v1/portal/applications/{app}/prepare take no body; the
// POST carries If-Match.

func TestIssue3371_WhatWasShownIsWhatIsSaved(t *testing.T) {
	s := newSchemaApp2709(t)
	name := endpointName("acc-3371")
	id := saveEndpointScript(t, s.admin, name, sqlEndpoint2709("SELECT count(*) AS n FROM "+s.schema+".invoices"), sample2696)
	s.admin.application(map[string]any{"command": "add_part", "application": s.name, "kind": "script", "part_id": id})
	path := "/api/v1/portal/applications/" + s.name + "/prepare"
	shown := s.admin.got(path)
	if len(rows(t, shown, "files")) != 1 || asString(shown["version"]) == "" {
		t.Fatalf("the plan: %s", asJSON(shown))
	}
	if status, out := s.admin.based(http.MethodPost, path, "0123456789abcdef", map[string]any{}); status != http.StatusConflict {
		t.Errorf("saving a plan that is not the one shown: %d %v", status, out)
	}
	if again := s.admin.got(path); again["version"] != shown["version"] {
		t.Errorf("the refused save changed a file: %s", asJSON(again))
	}
	status, saved := s.admin.based(http.MethodPost, path, asString(shown["version"]), map[string]any{})
	if status != http.StatusOK || saved["saved"] != true {
		t.Fatalf("saving the plan shown: %d %s", status, asJSON(saved))
	}
	if after := s.admin.got(path); len(rows(t, after, "files")) != 0 || after["ready"] != true {
		t.Errorf("after the save: %s", asJSON(after))
	}
}
