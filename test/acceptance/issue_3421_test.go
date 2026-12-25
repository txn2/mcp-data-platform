//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3421: who can use an automation.
//
// Wire forms: the grant and the key are JSON objects of strings and a list of roles. No
// parameter admits a second form.

// TestIssue3421_AccessEndsWithTheKey: a new key that takes the name of a deleted
// one has none of its access, to run the automation or to call its endpoint.
func TestIssue3421_AccessEndsWithTheKey(t *testing.T) {
	admin := connect(t)
	key := nonce("acc3421-")
	mint := func() *client {
		out := admin.does(http.StatusCreated, http.MethodPost, "/api/v1/admin/auth/keys", "", map[string]any{"name": key, "roles": []string{"collaborator"}, "expires_in": "1h"})
		return connectAs(t, fmt.Sprint(out["key"]))
	}
	drop := func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+key, http.NoBody) }
	t.Cleanup(drop)
	id, _ := admin.automation("acc3421", regionReport, nil, nil)
	grants := automationsAPI + "/" + id + "/grants"
	if status, out := admin.based(http.MethodPost, grants, "", map[string]any{"principal_kind": "api_key", "principal": key}); status < 400 {
		t.Fatalf("access was given to a key that does not exist: %v", out)
	}
	starts := func(c *client) int {
		status, _ := c.based(http.MethodPost, automationsAPI+"/"+id+"/runs", "", map[string]any{})
		return status
	}
	first := mint()
	if status, out := admin.based(http.MethodPost, grants, "", map[string]any{"principal_kind": "api_key", "principal": key}); status >= 300 {
		t.Fatalf("giving access: %d %v", status, out)
	}
	if status := starts(first); status >= 300 {
		t.Fatalf("the key with access is answered %d", status)
	}
	drop()
	left := rows(t, admin.got(grants), "data")
	if len(left) != 1 || left[0]["principal_kind"] != "deleted_key" {
		t.Errorf("after the key is deleted the page shows %v", left)
	}
	second := mint()
	awaited(t, "the new key is known", func() bool {
		status, _ := second.based(http.MethodGet, "/api/v1/portal/me", "", nil)
		return status == http.StatusOK
	})
	if status := starts(second); status < 400 {
		t.Errorf("a new key of the same name runs it: %d", status)
	}
	if was, is := "apikey:"+key, asString(second.got("/api/v1/portal/me")["user_id"]); is == was || !strings.HasPrefix(is, was+"~") {
		t.Errorf("the new key acts as %s, the deleted one did as %s", is, was)
	}
}

// TestIssue3421_AKeyActsAsItself: a key whose contact is a person has its own
// address and none of that person's things.
func TestIssue3421_AKeyActsAsItself(t *testing.T) {
	admin, owner := connect(t), connectAs(t, "acme-owner-key")
	name, prompt := nonce("acc3421c-"), nonce("acc3421-prompt-")
	owner.call("manage_prompt", map[string]any{"command": "create", "name": prompt, "content": "Hello"})
	t.Cleanup(func() { owner.call("manage_prompt", map[string]any{"command": "delete", "name": prompt}) })
	out := admin.does(http.StatusCreated, http.MethodPost, "/api/v1/admin/auth/keys", "",
		map[string]any{"name": name, "roles": []string{"collaborator"}, "email": "asset.owner@example.com", "expires_in": "1h"})
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	key := connectAs(t, fmt.Sprint(out["key"]))
	if me := key.got("/api/v1/portal/me"); me["email"] != name+"@apikey.local" || me["user_id"] != "apikey:"+name {
		t.Errorf("the key signs in as %v, %v", me["email"], me["user_id"])
	}
	if held := fmt.Sprint(owner.got("/api/v1/portal/prompts")); !strings.Contains(held, prompt) {
		t.Fatalf("the owner's own prompt is not in their list: %s", held)
	}
	if held := fmt.Sprint(key.got("/api/v1/portal/prompts")); strings.Contains(held, prompt) {
		t.Errorf("the key lists its contact's prompt")
	}
}
