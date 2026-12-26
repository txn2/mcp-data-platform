//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3380: what the head of every page of a site says and does:
// its name and description, whether somebody else changed it, and what waits on
// an administrator.
//
// Wire forms: PATCH /api/v1/portal/sites/{site} takes a JSON object of strings,
// with the version it began from in If-Match; PUT and DELETE
// .../requests/{id}/hidden take no body.

func TestIssue3380_ADescriptionIsNotWrittenOverSomebodyElses(t *testing.T) {
	s := site3378(t, "acc3380-", map[string]string{"index.html": "<h1>One</h1>"})
	from := asString(s.ok3378(t, s.key, http.MethodGet, "/facts", nil)["version"])
	status, saved := s.based3378(t, s.key, http.MethodPatch, "", from, map[string]any{"description": "Where to buy"})
	want2559(t, "describing it", status, http.StatusOK, saved)
	if saved["description"] != "Where to buy" || saved["version"] == from || saved["version"] == nil {
		t.Errorf("the answer is not the changed site: %v", saved["_raw"])
	}
	status, late := s.based3378(t, keyAdmin2604, http.MethodPatch, "", from, map[string]any{"description": "Something else"})
	if status != http.StatusConflict || late["changed_by"] != "asset.owner@example.com" || late["changed_at"] == nil {
		t.Errorf("a save from an older state: %d %v", status, late["_raw"])
	}
	if status, again := s.based3378(t, s.key, http.MethodPatch, "", asString(saved["version"]), map[string]any{"description": "Where to buy it"}); status != http.StatusOK {
		t.Errorf("saving again from the answer: %d %v", status, again["_raw"])
	}
}

func TestIssue3380_WhatWaitsAndWhatWasDeclinedIsShown(t *testing.T) {
	s := site3378(t, "acc3380-", map[string]string{"index.html": "<h1>One</h1>"})
	s.promote(t, "dev", "prod")
	sendsToApprovals2938(t, s.name, "prod")
	s.setEnv(t, s.key, "prod", map[string]any{"status": "redirect", "redirect_to": "https://sale.example.com", "keep_path": true})
	open := asList(s.ok3378(t, s.key, http.MethodGet, "/requests", nil)["items"])
	if len(open) != 1 || open[0]["kind"] != "redirect" || open[0]["status"] != "pending" || open[0]["redirect_to"] != "https://sale.example.com" {
		t.Fatalf("what waits: %v", open)
	}
	id := asString(open[0]["id"])
	s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodPost, "/requests/"+id+"/carry-out", nil)
	status, got := rest2559(t, keyAdmin2604, http.MethodPost, "/api/v1/portal/approvals/"+id+"/decide", map[string]any{"decision": "deny", "comment": "Not in December."})
	want2559(t, "declining it", status, http.StatusOK, got)
	declined := asList(s.ok3378(t, s.key, http.MethodGet, "/requests", nil)["items"])
	if len(declined) != 1 || declined[0]["status"] != "denied" || declined[0]["comment"] != "Not in December." {
		t.Fatalf("after it was declined: %v", declined)
	}
	s.ok3378(t, s.key, http.MethodPut, "/requests/"+id+"/hidden", nil)
	if left := asList(s.ok3378(t, s.key, http.MethodGet, "/requests", nil)["items"]); len(left) != 0 {
		t.Errorf("hidden, and still shown: %v", left)
	}
	s.ok3378(t, s.key, http.MethodDelete, "/requests/"+id+"/hidden", nil)
	if back := asList(s.ok3378(t, s.key, http.MethodGet, "/requests", nil)["items"]); len(back) != 1 {
		t.Errorf("brought back: %v", back)
	}
}

func TestIssue3380_AnApprovedRequestIsCarriedOutFromTheSite(t *testing.T) {
	s := site3378(t, "acc3380-", map[string]string{"index.html": "<h1>One</h1>"})
	s.promote(t, "dev", "prod")
	sendsToApprovals2938(t, s.name, "prod")
	s.setEnv(t, s.key, "prod", map[string]any{"status": "redirect", "redirect_to": "https://sale.example.com"})
	open := asList(s.ok3378(t, s.key, http.MethodGet, "/requests", nil)["items"])
	if len(open) != 1 {
		t.Fatalf("what waits: %v", open)
	}
	decideInPortal2643(t, asString(open[0]["id"]))
	s.ok3378(t, s.key, http.MethodPost, "/requests/"+asString(open[0]["id"])+"/carry-out", nil)
	prod := find3378(asList(s.ok3378(t, s.key, http.MethodGet, "", nil)["environments"]), "name", "prod")
	if prod["status"] != "redirect" {
		t.Errorf("prod after it: %v", prod)
	}
	if left := asList(s.ok3378(t, s.key, http.MethodGet, "/requests", nil)["items"]); len(left) != 0 {
		t.Errorf("carried out, and still waiting: %v", left)
	}
}
