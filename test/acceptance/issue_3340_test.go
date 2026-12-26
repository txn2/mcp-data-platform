//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3340: what insights changed on pages and in the catalog.
//
// Wire forms: undoing takes a reason, a string; no parameter admits a second
// form.

// TestIssue3340_AChangeSaysWhatWasThereAndIsUndone: it is listed with the page
// it wrote, shows the text, and undoing it takes the page away and sends the
// insight back to review with the reason.
func TestIssue3340_AChangeSaysWhatWasThereAndIsUndone(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	word := nonce("acc3340")
	insight, page, change, _ := applied3022(t, c, "Acceptance 3340: "+word+" is counted when paid.", "The "+word+" is counted when it is paid.")
	row := named(rows(t, c.got(changesAPI+"/list?f.on=mcp:knowledge_page:"+page), "items"), "id", change)
	if row == nil || row["status"] != "in_place" || row["kind"] != "page" || row["changed_by"] != devOwnerEmail || row["approved_by"] != devOwnerEmail {
		t.Fatalf("the change in the list: %v", row)
	}
	one := c.got(changesAPI + "/" + change)
	if named(rows(t, one, "insights"), "id", insight) == nil || len(rows(t, one, "parts")) == 0 {
		t.Fatalf("the change: %v", one)
	}
	undone := c.does(http.StatusOK, http.MethodPost, changesAPI+"/"+change+"/undo", "", map[string]any{"reason": "Only one region counts so."})
	if undone["status"] != "undone" || under(undone, "undone", "reason") != "Only one region counts so." {
		t.Errorf("after undoing it: %v", undone)
	}
	says(t, c.does(http.StatusConflict, http.MethodPost, changesAPI+"/"+change+"/undo", "", map[string]any{}), "This change was undone already.")
	if back := c.got(insightsAPI + "/" + insight); back["status"] != "waiting" || back["came_back"] != true {
		t.Errorf("the insight after it: %v", back)
	}
	connectAs(t, devAnalystKey).does(http.StatusForbidden, http.MethodGet, changesAPI+"/list", "", nil)
}

// TestIssue3340_AChangeStaysWithTheConnection: a change of a table is read and
// undone by those who may apply knowledge and reach the table's connection.
func TestIssue3340_AChangeStaysWithTheConnection(t *testing.T) {
	ref, _ := issue1921Dataset(t) // on the dev Trino connection "acme"
	admin := connect(t)
	reaching := connectAs(t, member1918(t, admin, "acme"))
	elsewhere := connectAs(t, member1918(t, admin, "acme-scratch"))
	out := reaching.call("apply_knowledge", map[string]any{
		"action": "apply", "entity_urn": ref.String(), "confirm": true,
		"changes": []map[string]any{{"change_type": "add_tag", "target": "", "detail": "acc3340"}},
	})
	change := asString(out["changeset_id"])
	if change == "" {
		t.Fatalf("no change was recorded: %v", out)
	}
	const older = "/api/v1/portal/knowledge/changesets"
	for path, list := range map[string]string{changesAPI: "/list?f.on=" + ref.String(), older: "?entity_urn=" + ref.String()} {
		reaching.does(http.StatusOK, http.MethodGet, path+"/"+change, "", nil)
		elsewhere.does(http.StatusNotFound, http.MethodGet, path+"/"+change, "", nil)
		if held := number(t, elsewhere.got(path+list), "total"); held != 0 {
			t.Errorf("%s counts %v changes of a table somebody does not reach", path, held)
		}
		if held := number(t, reaching.got(path+list), "total"); held != 1 {
			t.Errorf("%s holds %v changes for somebody who reaches the table, want 1", path, held)
		}
	}
	elsewhere.does(http.StatusNotFound, http.MethodPost, changesAPI+"/"+change+"/undo", "", map[string]any{})
	elsewhere.does(http.StatusNotFound, http.MethodPost, older+"/"+change+"/rollback", "", nil)
	reaching.does(http.StatusOK, http.MethodPost, older+"/"+change+"/rollback", "", nil)
}
