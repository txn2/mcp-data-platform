//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3309: Notifications finds a notice, marks it unread again and
// takes back marking all as read.
//
// Wire forms: POST /api/v1/portal/notifications/read and /unread take
// {"ids": [numbers]}; /read-all takes no body.

func TestIssue3309_NoticesAreFoundAndMarked(t *testing.T) {
	admin := connect(t)
	people := newPersona2290(t, admin, "3309", nil)
	me := newKeyed2907(t, admin, people, "3309")
	peer := newKeyed2907(t, admin, people, "3309s").c // its own notice allowance
	asset, name := asset2907(t, peer, "notices")
	share2908(t, peer, asset, me.email, "viewer")
	const base = "/api/v1/portal/notifications/"
	find := func(filter string) []map[string]any {
		return rows(t, me.c.got(base+"list?per_page=20&q="+url.QueryEscape(name)+filter), "items")
	}
	waitFor(t, "the notice of the share", func() (bool, string) { got := find("&f.unread=yes"); return len(got) == 1, fmt.Sprint(got) })
	if number2588(peer.got(base + "list?q=" + url.QueryEscape(me.email))["total"]) != 0 {
		t.Error("another person finds the notice")
	}
	status, read := me.c.rest(http.MethodPost, base+"read-all", http.NoBody)
	if status != http.StatusOK || len(find("&f.unread=yes")) != 0 {
		t.Fatalf("marking all as read: %d %v", status, read)
	}
	if status, out := undo3479(me.c, read); status >= http.StatusBadRequest || len(find("&f.unread=yes")) != 1 {
		t.Fatalf("undoing that: %d %v", status, out)
	}
	ids := jsonBody(t, map[string]any{"ids": []any{find("")[0]["id"]}})
	if status, out := me.c.rest(http.MethodPost, base+"read", ids); status >= http.StatusBadRequest || len(find("&f.unread=yes")) != 0 {
		t.Fatalf("marking one as read: %d %v", status, out)
	}
	ids = jsonBody(t, map[string]any{"ids": []any{find("")[0]["id"]}})
	if status, out := me.c.rest(http.MethodPost, base+"unread", ids); status != http.StatusOK || number2588(out["marked"]) != 1 || len(find("&f.unread=yes")) != 1 {
		t.Errorf("marking it unread: %d %v", status, out)
	}
}
