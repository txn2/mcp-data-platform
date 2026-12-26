//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Issue #3443: an administrator tries a tool out, with their own access or
// with the rights of a persona, and never with more than the persona has.
//
// Wire forms: the route takes one JSON object whose arguments are an object. No
// parameter admits a second form.

const try3443 = "/api/v1/admin/tools/"

// persona3443 is a persona that may not use a tool, or that may.
func persona3443(t *testing.T, c *client, tool string, may bool) string {
	t.Helper()
	for _, a := range rows(t, c.got(try3443+tool+"/page"), "access") {
		if a["may"] == may && a["persona"] != "admin" {
			return a["persona"].(string)
		}
	}
	t.Fatalf("no persona with may=%v for %s", may, tool)
	return ""
}

func TestIssue3443_ARunHasTheRightsOfThePersonaAndTheNameOfTheAdministrator(t *testing.T) {
	c := connect(t)
	who := persona3443(t, c, "list_connections", true)
	status, out := c.based(http.MethodPost, try3443+"list_connections/try", "", map[string]any{"persona": who})
	if status != http.StatusOK || out["outcome"] != "worked" || out["persona"] != who || !strings.HasPrefix(asString(out["rights"]), "The call used the permissions of the persona ") {
		t.Fatalf("running as %s: %d %v", who, status, out)
	}
	path := "/api/v1/admin/audit/events?per_page=5&tool_name=list_connections&start_time=" + url.QueryEscape(time.Now().Add(-time.Minute).UTC().Format(time.RFC3339))
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(250 * time.Millisecond) {
		for _, row := range rows(t, c.got(path), "data") {
			purpose, _ := row["purpose"].(string)
			if row["persona"] == who && row["user_id"] != "" && strings.HasPrefix(purpose, "Tested with the permissions of the persona ") {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the log has no call of the administrator with the persona")
		}
	}
}

func TestIssue3443_WhatThePersonaMayNotIsRefused(t *testing.T) {
	c := connect(t)
	who := persona3443(t, c, "trino_execute", false)
	_, out := c.based(http.MethodPost, try3443+"trino_execute/try", "", map[string]any{"persona": who, "arguments": map[string]any{"sql": "SELECT 1"}})
	if out["outcome"] != "refused" || out["reason"] != "persona" {
		t.Errorf("a tool the persona may not use: %v", out)
	}
	for _, body := range []map[string]any{
		{"persona": "no-such-persona"},
		{"persona": who, "arguments": map[string]any{"connection": "platform-admin"}},
	} {
		if status, out := c.based(http.MethodPost, try3443+"list_connections/try", "", body); status != http.StatusBadRequest || out["detail"] == "" {
			t.Errorf("%v: %d %v", body, status, out)
		}
	}
	if status, _ := c.based(http.MethodPost, try3443+"run_script/try", "", map[string]any{"persona": who}); status != http.StatusBadRequest {
		t.Errorf("an automation as a persona: %d", status)
	}
	for tool, command := range map[string]string{"manage_script": "run_draft", "manage_application": "release", "manage_site": "publish", "manage_approval": "decide"} {
		body := map[string]any{"persona": who, "arguments": map[string]any{"command": command}}
		if status, out := c.based(http.MethodPost, try3443+tool+"/try", "", body); status != http.StatusBadRequest || out["detail"] == "" {
			t.Errorf("%s %s as a persona: %d %v", tool, command, status, out)
		}
	}
}

func TestIssue3443_AMemberTriesNothing(t *testing.T) {
	analyst := connectAs(t, devAnalystKey)
	status, _ := analyst.rest(http.MethodPost, try3443+"list_connections/try", jsonBody(t, map[string]any{"persona": "admin"}))
	if status != http.StatusForbidden {
		t.Errorf("an analyst runs a tool as an administrator: %d", status)
	}
}
