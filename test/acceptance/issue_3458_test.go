//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3458: one catalog, its versions and its API descriptions.
//
// Wire forms: connections is an array of strings, the rest are strings. No
// parameter admits a second form.

// TestIssue3458_ANewVersionTakesTheConnections, after what it lacks was told.
func TestIssue3458_ANewVersionTakesTheConnections(t *testing.T) {
	admin := connect(t)
	old := asString(admin.catalogMade(nonce("acc3458"), "1", fixtureSpec(""))["id"])
	name := admin.serviceMade(old)
	next := asString(admin.does(http.StatusCreated, http.MethodPost, catalogsAPI+"/"+old+"/copy", "", map[string]any{"version": "2"})["id"])
	t.Cleanup(func() { admin.rest(http.MethodDelete, catalogsAPI+"/"+next, http.NoBody) })
	t.Cleanup(func() {
		admin.based(http.MethodPost, catalogsAPI+"/"+next+"/move-connections", "", map[string]any{"to": old, "connections": []any{"api/" + name}})
	})
	admin.does(http.StatusOK, http.MethodPost, catalogsAPI+"/"+next+"/specs/default/replace", "", map[string]any{"content": fixtureSpec("echo")})
	missing := admin.got(catalogsAPI + "/" + old + "/missing-in/" + next)
	if ops := rows(t, missing, "operations"); missing["total"] != float64(1) || len(ops) != 1 || ops[0]["id"] != "echo" {
		t.Fatalf("version 2 lacks %v, want echo", missing)
	}
	moved := admin.does(http.StatusOK, http.MethodPost, catalogsAPI+"/"+old+"/move-connections", "", map[string]any{"to": next, "connections": []any{"api/" + name}})
	if done, _ := moved["applied"].([]any); len(done) != 1 {
		t.Fatalf("moving the connection: %v", moved)
	}
	if now := admin.got("/api/v1/apis/" + name + "/operation-list"); now["total"] != float64(2) {
		t.Errorf("the connection has %v operations after the move, want 2", now["total"])
	}
}

// TestIssue3458_AReplacedDescriptionIsTakenBack.
func TestIssue3458_AReplacedDescriptionIsTakenBack(t *testing.T) {
	admin := connect(t)
	made := admin.catalogMade(nonce("acc3458r"), "1", fixtureSpec(""))
	path := catalogsAPI + "/" + asString(made["id"])
	opened := asString(firstDescription(t, made)["revision"])
	replaced := admin.does(http.StatusOK, http.MethodPost, path+"/specs/default/replace", opened, map[string]any{"content": fixtureSpec("echo")})
	if replaced["operations"] != float64(2) {
		t.Fatalf("after the replacement the catalog has %v operations", replaced["operations"])
	}
	refused := admin.does(http.StatusConflict, http.MethodPost, path+"/specs/default/replace", opened, map[string]any{"content": fixtureSpec("whoami")})
	if refused["type"] != "urn:mcp-data-platform:problem:changed-since" {
		t.Errorf("another text from an old page: %v", refused)
	}
	admin.undoes(replaced)
	if now := admin.got(path + "/detail"); now["operations"] != float64(3) {
		t.Errorf("after the undo the catalog has %v operations", now["operations"])
	}
	// The settings leave the text alone, so a new text is no reason to refuse them.
	admin.does(http.StatusOK, http.MethodPost, path+"/specs/default/replace", "", map[string]any{"content": fixtureSpec("echo")})
	named := admin.does(http.StatusOK, http.MethodPatch, path+"/specs/default", opened, map[string]any{"title": "Orders"})
	if named["operations"] != float64(2) || firstDescription(t, named)["own_title"] != "Orders" {
		t.Errorf("a title from a page opened before the text changed: %v", named)
	}
	refused = admin.does(http.StatusConflict, http.MethodPatch, path+"/specs/default", opened, map[string]any{"title": "Late"})
	if refused["type"] != "urn:mcp-data-platform:problem:changed-since" {
		t.Errorf("a title from a page opened before the title changed: %v", refused)
	}
}
