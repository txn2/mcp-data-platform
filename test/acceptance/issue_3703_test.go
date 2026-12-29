//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #3703: an administrator corrects, archives and consolidates a memory
// that another person wrote.
//
// Wire forms: command, id, duplicate_id and content of memory_manage are
// strings, and so are content, category and confidence of the admin route. None
// admits a second form.

const (
	adminMemories3703  = "/api/v1/admin/memory/records"
	portalMemories3703 = "/api/v1/portal/memory/records"
)

// memory3703 is a preference that c writes, which nothing else resembles.
func memory3703(t *testing.T, c *client, text string) string {
	t.Helper()
	return captureMemory1625(t, c, text, "personal_preference", nil)
}

// refused3703 sends a memory_manage command that must be refused with words.
func refused3703(t *testing.T, c *client, args map[string]any, words string) {
	t.Helper()
	res, text, err := c.callRaw("memory_manage", args)
	if err != nil {
		t.Fatalf("%v: %v", args["command"], err)
	}
	if !res.IsError || !strings.Contains(text, words) {
		t.Errorf("%v answers %q, want a refusal with %q", args["command"], text, words)
	}
}

// changedBy3703 fails unless the author's own page says that the administrator
// changed the memory since the test began.
func changedBy3703(t *testing.T, page map[string]any, admin string, since time.Time) {
	t.Helper()
	if by := asString(under(page, "changed", "by")); admin == "" || !strings.EqualFold(by, admin) {
		t.Errorf("the author's page says it was changed by %q, want %q: %v", by, admin, page["changed"])
	}
	at, err := time.Parse(time.RFC3339, asString(under(page, "changed", "at")))
	if err != nil || at.Before(since.Add(-time.Minute)) {
		t.Errorf("the author's page says it was changed at %v (%v)", under(page, "changed", "at"), err)
	}
}

// admin3703 is who the administrator's key acts as, as the platform records it.
func admin3703(t *testing.T, admin *client) string {
	t.Helper()
	id := memory3703(t, admin, "Acceptance 3703: "+nonce("who")+" is written by the administrator.")
	return asString(admin.got(adminMemories3703 + "/" + id)["created_by"])
}

// TestIssue3703_AnAdministratorCorrectsAnothersMemory: the author stays, search
// finds the new text, and the author reads who changed it and when.
func TestIssue3703_AnAdministratorCorrectsAnothersMemory(t *testing.T) {
	began := time.Now()
	admin, author := connect(t), connectAs(t, devOwnerAPIKey)
	was, now := nonce("acc3703was"), nonce("acc3703now")
	id := memory3703(t, author, "Acceptance 3703: "+was+" comes before every report.")
	if page := author.got(portalMemories3703 + "/" + id); page["changed"] != nil {
		t.Errorf("nobody changed it yet: %v", page["changed"])
	}
	text := "Acceptance 3703: " + now + " comes after every report."
	admin.call("memory_manage", map[string]any{"command": "update", "id": id, "content": text})

	record := admin.got(adminMemories3703 + "/" + id)
	if record["created_by"] != devOwnerEmail || record["content"] != text {
		t.Errorf("after the correction: %v", record)
	}
	found := author.call("search", map[string]any{
		"intent": now + " comes after every report", "sources": []any{"memory"},
		"purpose": "Acceptance: the corrected memory is found.",
	})
	if answer := asJSON(found); !strings.Contains(answer, now) || strings.Contains(answer, was) {
		t.Errorf("search does not find the new text alone: %s", answer)
	}
	page := author.got(portalMemories3703 + "/" + id)
	if page["text"] != text {
		t.Errorf("the author's page: %v", page)
	}
	changedBy3703(t, page, admin3703(t, admin), began)
}

// TestIssue3703_AnAdministratorArchivesAndConsolidates memories of one other
// person, and not of two people.
func TestIssue3703_AnAdministratorArchivesAndConsolidates(t *testing.T) {
	began := time.Now()
	admin, author, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	gone := memory3703(t, author, "Acceptance 3703: "+nonce("gone")+" is about tea in the morning.")
	keep := memory3703(t, author, "Acceptance 3703: "+nonce("keep")+" says charts have a title.")
	dup := memory3703(t, author, "Acceptance 3703: "+nonce("dup")+" wants numbers rounded to thousands.")
	peers := memory3703(t, peer, "Acceptance 3703: "+nonce("peers")+" writes dates with the month first.")

	refused3703(t, admin, map[string]any{"command": "consolidate", "id": peers, "duplicate_id": dup}, "two people")
	if status := admin.got(adminMemories3703 + "/" + dup)["status"]; status != "active" {
		t.Errorf("the refused consolidation left the duplicate %v", status)
	}
	admin.call("memory_manage", map[string]any{"command": "forget", "id": gone})
	admin.call("memory_manage", map[string]any{"command": "consolidate", "id": keep, "duplicate_id": dup})

	who := admin3703(t, admin)
	for id, status := range map[string]string{gone: "archived", dup: "superseded", keep: "active"} {
		record := admin.got(adminMemories3703 + "/" + id)
		if record["status"] != status || record["created_by"] != devOwnerEmail {
			t.Errorf("%s is %v of %v, want %s of its author", id, record["status"], record["created_by"], status)
		}
		if status != "active" {
			changedBy3703(t, author.got(portalMemories3703+"/"+id), who, began)
		}
	}
}

// TestIssue3703_WhoIsNoAdministratorChangesNothingOfAnother, through the tool
// or the admin route.
func TestIssue3703_WhoIsNoAdministratorChangesNothingOfAnother(t *testing.T) {
	admin, author, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id := memory3703(t, author, "Acceptance 3703: "+nonce("mine")+" keeps the first column narrow.")
	other := memory3703(t, author, "Acceptance 3703: "+nonce("too")+" prefers euros over dollars.")
	before := asJSON([]any{admin.got(adminMemories3703 + "/" + id), admin.got(adminMemories3703 + "/" + other)})

	refused3703(t, peer, map[string]any{"command": "update", "id": id, "content": "Somebody else wrote this instead."}, "you can only update your own memories")
	refused3703(t, peer, map[string]any{"command": "forget", "id": id}, "you can only archive your own memories")
	refused3703(t, peer, map[string]any{"command": "consolidate", "id": id, "duplicate_id": other}, "you can only consolidate your own memories")
	peer.does(http.StatusForbidden, http.MethodPatch, adminMemories3703+"/"+id, "", map[string]any{"content": "Somebody else wrote this instead."})
	peer.does(http.StatusForbidden, http.MethodPost, adminMemories3703+"/"+id+"/forget", "", nil)

	if after := asJSON([]any{admin.got(adminMemories3703 + "/" + id), admin.got(adminMemories3703 + "/" + other)}); after != before {
		t.Errorf("a refused change wrote something:\n%s\n%s", before, after)
	}
}

// TestIssue3703_AnOlderVersionIsRefused, for an administrator too, and the
// admin route corrects and archives from the version there is.
func TestIssue3703_AnOlderVersionIsRefused(t *testing.T) {
	began := time.Now()
	admin, author := connect(t), connectAs(t, devOwnerAPIKey)
	word := nonce("acc3703")
	id := memory3703(t, author, "Acceptance 3703: "+word+" is what the administrator reads.")
	route := adminMemories3703 + "/" + id
	read := asString(admin.got(route)["version"])
	author.call("memory_manage", map[string]any{"command": "update", "id": id, "content": "Acceptance 3703: " + word + " was changed by its author."})

	change := map[string]any{"content": "Acceptance 3703: " + word + " is what the administrator wants."}
	for _, refused := range []map[string]any{
		admin.does(http.StatusConflict, http.MethodPatch, route, read, change),
		admin.does(http.StatusConflict, http.MethodPost, route+"/forget", read, nil),
	} {
		if refused["changed_by"] != devOwnerEmail {
			t.Errorf("the refusal does not say who changed it: %v", refused)
		}
	}
	now := admin.got(route)
	if now["status"] != "active" || !strings.Contains(asString(now["content"]), "by its author") {
		t.Errorf("a refused change wrote something: %v", now)
	}
	done := admin.does(http.StatusOK, http.MethodPatch, route, asString(now["version"]), change)
	if done["content"] != change["content"] || done["created_by"] != devOwnerEmail {
		t.Errorf("a correction of the version there is: %v", done)
	}
	if gone := admin.does(http.StatusOK, http.MethodPost, route+"/forget", asString(done["version"]), nil); gone["status"] != "archived" {
		t.Errorf("after archiving it: %v", gone)
	}
	changedBy3703(t, author.got(portalMemories3703+"/"+id), admin3703(t, admin), began)
}

// TestIssue3703_AnAppliedInsightKeepsItsText, and the refusal names the way to
// correct it.
func TestIssue3703_AnAppliedInsightKeepsItsText(t *testing.T) {
	admin, author := connect(t), connectAs(t, devOwnerAPIKey)
	text := "Acceptance 3703: " + nonce("applied") + " counts a sale when it is paid."
	id := capture3022(t, author, text)
	admin.call("apply_knowledge", map[string]any{"action": "approve", "insight_ids": []any{id}})
	applied := admin.call("apply_knowledge", map[string]any{
		"action": "apply", "sink": "knowledge_page", "confirm": true, "insight_ids": []any{id},
		"page": map[string]any{
			"slug": nonce("acceptance-3703-"), "title": "Acceptance 3703 when a sale counts",
			"summary": "Written by the #3703 acceptance run.", "body": text, "force_new": true,
		},
	})
	if asString(applied["page_id"]) == "" {
		t.Fatalf("the insight was not applied: %v", applied)
	}

	change := "Acceptance 3703: a sale counts when it is ordered."
	refused3703(t, admin, map[string]any{"command": "update", "id": id, "content": change}, "memory_capture")
	says(t, admin.does(http.StatusConflict, http.MethodPatch, adminMemories3703+"/"+id, "", map[string]any{"content": change}), "memory_capture")
	if record := admin.got(adminMemories3703 + "/" + id); record["content"] != text {
		t.Errorf("a refused change wrote something: %v", record)
	}
}
