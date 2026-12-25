//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3435: the Dashboard counts the calls of agents and says what needs an
// administrator.
//
// Wire forms: the routes take strings in the address. No parameter admits a
// second form.

func TestIssue3435_TheDashboardCountsTheCalls(t *testing.T) {
	c := connect(t)
	const page = "/api/v1/admin/dashboard/mcp?at=1h&tz=UTC"
	calls := func() float64 {
		now, _ := c.got(page)["now"].(map[string]any)
		n, _ := now["calls"].(float64)
		return n
	}
	before := calls()
	c.call("list_connections", map[string]any{})
	waitFor(t, "the call to be counted", func() (bool, string) { return calls() > before, "the number is the same" })
	out := c.got(page)
	if by, _ := out["by"].(map[string]any); out["recording"] != true || by["tool"] == nil || len(rows(t, out, "steps")) == 0 {
		t.Errorf("the numbers of the calls: %v", out)
	}
	if n := len(rows(t, c.got("/api/v1/admin/dashboard/rhythm?of=calls&tz=Europe/Berlin"), "hours")); n != 7*24 {
		t.Errorf("a week has %d hours", n)
	}
	if status, _ := c.rest(http.MethodGet, "/api/v1/admin/dashboard/mcp?at=soon", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a time that is none: %d", status)
	}
}

// TestIssue3435_WhatNeedsAttentionIsCheckedAgain: each entry says which part
// of the Dashboard it belongs to, and "check again" gives a new time.
func TestIssue3435_WhatNeedsAttentionIsCheckedAgain(t *testing.T) {
	c := connect(t)
	const page = "/api/v1/admin/dashboard/attention?fresh=true"
	first := c.got(page)
	for _, one := range rows(t, first, "items") {
		if one["kind"] == nil || one["tab"] == nil {
			t.Errorf("an entry leads nowhere: %v", one)
		}
	}
	if again := c.got(page); again["checked_at"] == first["checked_at"] {
		t.Errorf("it was not checked again: %v", again["checked_at"])
	}
	onlyAdministrators(t, page, "/api/v1/admin/dashboard/mcp", "/api/v1/admin/dashboard/rhythm")
}
