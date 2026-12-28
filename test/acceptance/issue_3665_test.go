//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"testing"
	"time"
)

// Issue #3665: the widget Prompts of Home reads the prompts a person has for use
// today: one that is off, outdated, replaced or waits for approval is not among
// them, and an administrator has no more of them than anyone else.
//
// Wire forms: GET /api/v1/portal/prompts/list takes usable, show, sort, q and
// per_page in the query; the bulk route takes a JSON object with ids as an array
// of strings.

func names3665(t *testing.T, c *client, query string) []string {
	t.Helper()
	out := []string{}
	for _, it := range rows(t, c.got(promptsAPI+"/list?usable=true&per_page=50"+query), "items") {
		out = append(out, asString(it["name"]))
	}
	return out
}

func TestIssue3665_WhatIsOffWaitsOrWasReplacedIsNotListed(t *testing.T) {
	owner, peer, admin := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), connect(t)
	word := nonce("acc3665")
	add := func(more string, public bool) string {
		if !public {
			return asString(owner.promptMade(word+more, "Read the sales.", nil)["id"])
		}
		made := admin.does(http.StatusOK, http.MethodPost, adminPromptsAPI+"/create", "", map[string]any{"name": word + more, "display_name": word + more, "content": "The text.", "scope": "global"})
		id := asString(made["id"])
		admin.promptGone(id)
		return id
	}
	add("-own", false)
	offered := add("-offered", false)
	off := add("-off", true)
	outdated := add("-outdated", true)
	replaced := add("-replaced", true)
	library := add("-library", true)
	q := "&sort=name&q=" + word
	before := []string{word + "-library", word + "-off", word + "-outdated", word + "-replaced", word + "-offered", word + "-own"}
	if got := names3665(t, owner, q); len(got) != len(before) {
		t.Fatalf("before anything changed: %v", got)
	}

	owner.does(http.StatusOK, http.MethodPost, promptsAPI+"/"+offered+"/offer", "", map[string]any{"scope": "global"})
	for action, id := range map[string]string{"off": off, "outdated": outdated, "replace": replaced} {
		args := map[string]any{}
		if action == "replace" {
			args["by"] = library
		}
		admin.does(http.StatusOK, http.MethodPost, adminPromptsAPI+"/bulk", "", map[string]any{"action": action, "ids": []string{id}, "args": args})
	}
	for query, want := range map[string][]string{"": {word + "-library", word + "-own"}, "&show=mine": {word + "-own"}, "&show=library": {word + "-library"}} {
		got := names3665(t, owner, q+query)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("with %q: %v, want %v", query, got, want)
		}
	}
	for who, c := range map[string]*client{"somebody else": peer, "an administrator": admin} {
		if got := names3665(t, c, q); !slices.Equal(got, []string{word + "-library"}) {
			t.Errorf("%s has %v for use, want the one of the library", who, got)
		}
	}
	if status, _ := owner.rest(http.MethodGet, promptsAPI+"/list?usable=maybe", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("another value answers %d", status)
	}
}

func TestIssue3665_TheMostUsedIsFirst(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	word := nonce("acc3665r")
	owner.promptMade(word+"-a", "Never used.", nil)
	owner.promptMade(word+"-b", "Used.", nil)
	if text := owner.promptText("personal-"+word+"-b", nil); text != "Used." {
		t.Fatalf("an assistant gets %q", text)
	}
	pollUntil(t, "the run is counted", 20*time.Second, func() (bool, string) {
		got := names3665(t, owner, "&show=mine&sort=-runs&q="+word)
		return slices.Equal(got, []string{word + "-b", word + "-a"}), asJSON(got)
	})
	first := rows(t, owner.got(promptsAPI+"/list?usable=true&show=mine&sort=-runs&q="+word), "items")[0]
	if number2588(first["runs"]) != 1 {
		t.Errorf("it was run %v times", first["runs"])
	}
	if got := names3665(t, owner, "&show=mine&sort=-changed&q="+word); !slices.Equal(got, []string{word + "-b", word + "-a"}) {
		t.Errorf("the last changed is not first: %v", got)
	}
}
