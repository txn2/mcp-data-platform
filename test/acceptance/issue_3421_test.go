//go:build integration

package acceptance

import (
	"encoding/json"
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

const issue3421Who = `def handle(req):
    """Answers with the address of its caller."""
    return {"json": {"email": req["caller"]["email"]}}
`

// TestIssue3421_AnEndpointKnowsAProgramByItsContact: an application that keeps
// its customers by the address their key was made with goes on finding them, on
// each replica, and a key whose contact is a person is not taken for them.
func TestIssue3421_AnEndpointKnowsAProgramByItsContact(t *testing.T) {
	admin := connect(t)
	name := endpointName("acc-3421-who")
	saveEndpointScript(t, admin, name, issue3421Who, `{"params": {}, "caller": {"email": "a@example.com"}}`)
	bindEndpoint(t, admin, name, "", map[string]any{"endpoint": name, "auth_mode": "authenticated", "callers": []string{"*"}})
	for contact, want := range map[string]string{"program": "", "asset.owner@example.com": "own"} {
		key := nonce("acc3421w-")
		if contact == "program" {
			contact = key + "@keys.example.com"
		}
		if want == "own" {
			want = key + "@apikey.local"
		} else {
			want = contact
		}
		out := admin.does(http.StatusCreated, http.MethodPost, "/api/v1/admin/auth/keys", "",
			map[string]any{"name": key, "roles": []string{"collaborator"}, "email": contact, "expires_in": "1h"})
		t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+key, http.NoBody) })
		forEachReplica(t, func(t *testing.T, c *client) {
			got := endpointRequest(t, c.base, http.MethodGet, "/endpoints/"+name, bearer(fmt.Sprint(out["key"])), "")
			if got.status != http.StatusOK || !strings.Contains(got.body, `"`+want+`"`) {
				t.Errorf("a key with the contact %s: %d %s, want %s", contact, got.status, got.body, want)
			}
		})

	}
}

const issue3421Claim = `def ask(name):
    """The key of one customer, as the platform is asked for it."""
    return {"connection": "platform-admin", "method": "POST", "path": "/api/v1/admin/auth/keys", "purpose": "Makes a customer's key",
        "body": {"name": name, "email": name + "@keys.example.com", "roles": ["collaborator"], "expires_in": "1h"}}

def handle(req):
    """Makes a customer's key and answers with it once."""
    call = ask((req["json"] or {}).get("name", ""))
    made = platform.call("api_invoke_endpoint", call, on_error = "return") if req["json"] else {}
    return {"status": made.get("status") or 400, "json": {"key": (made.get("body") or {}).get("key")}}
`

// TestIssue3421_AnApplicationMakesItsCustomersKeys: an automation makes a key
// with the platform's own API and the customer who gets it is known by it,
// while an assistant that asks for one is refused.
func TestIssue3421_AnApplicationMakesItsCustomersKeys(t *testing.T) {
	admin := connect(t)
	who, claim := endpointName("acc-3421-api"), endpointName("acc-3421-claim")
	saveEndpointScript(t, admin, who, issue3421Who, `{"params": {}, "caller": {"email": "a@example.com"}}`)
	bindEndpoint(t, admin, who, "", map[string]any{"endpoint": who, "auth_mode": "authenticated", "callers": []string{"*"}})
	saveEndpointScript(t, admin, claim, issue3421Claim, `{"params": {}, "json": None, "caller": None}`)
	bindEndpoint(t, admin, claim, "", map[string]any{"endpoint": claim, "methods": []string{"POST"}, "auth_mode": "authenticated", "callers": []string{"*"}})

	name := nonce("acc3421k-")
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	asks := bearer(admin.apiKey)
	asks.Set("Content-Type", "application/json")
	got := endpointRequest(t, admin.base, http.MethodPost, "/endpoints/"+claim, asks, `{"name":"`+name+`"}`)
	var made struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal([]byte(got.body), &made); err != nil || got.status != http.StatusCreated || made.Key == "" {
		t.Fatalf("the application makes a key: %d %v", got.status, err)
	}
	seen := endpointRequest(t, admin.base, http.MethodGet, "/endpoints/"+who, bearer(made.Key), "")
	if seen.status != http.StatusOK || !strings.Contains(seen.body, `"`+name+`@keys.example.com"`) {
		t.Errorf("the customer's request: %d %s", seen.status, seen.body)
	}

	other := nonce("acc3421k-")
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+other, http.NoBody) })
	out := admin.call("api_invoke_endpoint", map[string]any{"connection": "platform-admin", "method": "POST", "path": "/api/v1/admin/auth/keys",
		"body": map[string]any{"name": other, "roles": []string{"collaborator"}, "expires_in": "1h"}, "purpose": "Acceptance for #3421: an assistant gets no key"})
	if fmt.Sprint(out["status"]) != "403" {
		t.Errorf("an assistant that asks for a key: status %v", out["status"])
	}
}
