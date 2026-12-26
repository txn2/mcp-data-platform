//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3484: users are found by how they have access, several change at
// once, and a change is told before it is made and can be taken back.
//
// Wire forms: GET /api/v1/admin/people/list takes query strings; POST .../new, /known,
// /access and /access/check take JSON objects with arrays of strings.

const people3484 = "/api/v1/admin/people"

// user3484 adds somebody who has not signed in yet.
func user3484(t *testing.T, admin *client, personas ...string) string {
	t.Helper()
	email := endpointName("acc-user") + "@example.com"
	status, out := admin.based(http.MethodPost, people3484+"/new", "", map[string]any{
		"users": []map[string]any{{"email": email, "first_name": "Ada", "last_name": "Test"}}, "personas": append([]string{}, personas...),
	})
	if status >= http.StatusBadRequest || len(rows(t, out, "added")) != 1 {
		t.Fatalf("adding a user: %d %v", status, out)
	}
	t.Cleanup(func() {
		admin.based(http.MethodPost, people3484+"/access", "", map[string]any{"people": []string{email}, "no_access": true})
	})
	return email
}

func TestIssue3484_APersonaIsGivenToSeveralAndTakenBack(t *testing.T) {
	admin := connect(t)
	name := persona3479(t, admin, endpointName("acc-role"))
	a, b := user3484(t, admin), user3484(t, admin)
	give := map[string]any{"people": []string{a, b}, "add_personas": []string{name}}
	if status, check := admin.based(http.MethodPost, people3484+"/access/check", "", give); status != http.StatusOK || number2588(check["changes"]) != 2 {
		t.Fatalf("what would change: %d %s", status, asJSON(check))
	}
	if found := rows(t, admin.got(people3484+"/list?f.persona="+name), "users"); len(found) != 0 {
		t.Fatalf("the check changed something: %s", asJSON(found))
	}
	status, changed := admin.based(http.MethodPost, people3484+"/access", "", give)
	if status != http.StatusOK || number2588(changed["changed"]) != 2 {
		t.Fatalf("giving a persona: %d %s", status, asJSON(changed))
	}
	if found := rows(t, admin.got(people3484+"/list?f.persona="+name+"&sort=name"), "users"); len(found) != 2 {
		t.Errorf("who has it: %s", asJSON(found))
	}
	if status, out := undo3479(admin, changed); status >= http.StatusBadRequest {
		t.Fatalf("undo: %d %v", status, out)
	}
	if found := rows(t, admin.got(people3484+"/list?f.persona="+name), "users"); len(found) != 0 {
		t.Errorf("after undo: %s", asJSON(found))
	}
	if known := rows(t, admin.got(people3484+"/list?q="+a), "users"); len(known) != 1 {
		t.Errorf("found by address: %s", asJSON(known))
	}
	onlyAdministrators(t, people3484+"/list")
}
