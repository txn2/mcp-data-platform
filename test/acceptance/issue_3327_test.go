//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3327: several people and personas are added in one call, all of them
// or none; the page says beforehand who could do less or more; and a team names the
// line that decides what a person may do.
//
// Wire forms: POST .../members takes members as an array of objects of strings; POST
// .../members/preview takes set and remove as such arrays; the GETs take no parameter.

func TestIssue3327_SeveralAreAddedAllOrNone(t *testing.T) {
	w := newWork3259(t, "Team")
	add := func(members ...any) (int, map[string]any) {
		return w.lead.rest(http.MethodPost, w.path("/members"), jsonBody(t, map[string]any{"members": members}))
	}
	peer, wrong := map[string]any{"email": emailPeer2892, "role": "member"}, map[string]any{"email": "someone@example.com", "role": "captain"}
	if status, out := add(peer, wrong); status != http.StatusBadRequest {
		t.Fatalf("one good line and one bad: %d %v", status, out)
	}
	if own := rows(t, w.lead.got(w.path("/team")), "own"); len(own) != 1 {
		t.Errorf("a refused call added somebody: %v", own)
	}
	status, out := add(peer, map[string]any{"persona": "collaborator", "role": "viewer"})
	if status != http.StatusOK || len(rows(t, out, "members")) != 2 {
		t.Fatalf("a person and a persona: %d %v", status, out)
	}
	if own := rows(t, w.lead.got(w.path("/team")), "own"); len(own) != 3 {
		t.Errorf("the team: %v", own)
	}
	if head := w.lead.got(w.path("/header")); number2588(head["team"]) != 3 {
		t.Errorf("the number beside Team counts the lines of the page: %v", head["team"])
	}
	if status, _ := w.peer.rest(http.MethodPost, w.path("/members"), jsonBody(t, map[string]any{"members": []any{peer}})); status != http.StatusForbidden {
		t.Errorf("a Member adding people: %d", status)
	}
}

func TestIssue3327_WhatAChangeWouldDoIsShownBefore(t *testing.T) {
	w := newWork3259(t, "Preview")
	w.member(t, emailPeer2892, "member")
	status, out := w.lead.rest(http.MethodPost, w.path("/members/preview"), jsonBody(t, map[string]any{"set": []any{map[string]any{"email": emailPeer2892, "role": "viewer"}}}))
	shifts := asList(out["shifts"])
	if status != http.StatusOK || len(shifts) != 1 || shifts[0]["email"] != emailPeer2892 || shifts[0]["less"] != true || asMap(shifts[0]["then"])["role"] != "viewer" {
		t.Errorf("making the Member a Viewer: %d %v", status, out)
	}
	status, out = w.lead.rest(http.MethodPost, w.path("/members/preview"), jsonBody(t, map[string]any{"remove": []any{map[string]any{"email": emailPeer2892}}}))
	if status != http.StatusOK || number2588(out["drops"]) != 1 {
		t.Errorf("taking them off: %d %v", status, out)
	}
	if you := asMap(w.peer.got(w.path("/team"))["you"]); you["role"] != "member" {
		t.Errorf("asking changed the team: %v", you)
	}
}
