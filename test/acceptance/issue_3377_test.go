//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3377: the secrets people entered are listed without a value, and which
// connections may use them is saved against the list the page showed.
//
// Wire forms: GET .../secrets/list takes q, f.<name> and sort; PUT .../secret-connections
// takes connections as an array of strings, with If-Match; GET .../secrets/usable takes q,
// f.connection and sort.

func TestIssue3377_TheConnectionsAreSavedOverWhatWasShown(t *testing.T) {
	admin := connect(t)
	base := "/api/v1/portal/applications/" + app2539(t, admin, admin, "secrets3377")
	out := admin.got(base + "/secrets/list?sort=-entered")
	opened := asString(out["version"])
	if opened == "" || !strings.HasPrefix(asString(out["prefix"]), "app/") || number2588(out["total"]) != 0 {
		t.Fatalf("an application nobody entered a secret for: %v", out)
	}
	status, saved := admin.based(http.MethodPut, base+"/secret-connections", opened, map[string]any{"connections": []string{conn2539}})
	if status != http.StatusOK || saved["version"] == opened || !strings.Contains(asJSON(saved["connections"]), conn2539) {
		t.Fatalf("saving the connections: %d %v", status, saved)
	}
	if status, out := admin.based(http.MethodPut, base+"/secret-connections", opened, map[string]any{"connections": []string{}}); status != http.StatusConflict {
		t.Errorf("a save over it: %d %v", status, out)
	}
	if status, _ := connectAs(t, devAnalystKey).rest(http.MethodGet, base+"/secrets/list", http.NoBody); status/100 != 4 {
		t.Errorf("an analyst reads the secrets: %d", status)
	}
}

// An owner is offered the names of the secrets their persona may use, without a value, and
// a member who does not manage the application is refused.
func TestIssue3377_TheSecretsAnOwnerMayNameAreListed(t *testing.T) {
	admin := connect(t)
	base := "/api/v1/portal/applications/" + app2539(t, admin, admin, "usable3377")
	name, value := "acc3377-"+unique1579(), "not-to-be-seen-3377"
	path := "/api/v1/admin/secrets/" + name
	if status := admin.restJSON(http.MethodPut, path, map[string]any{"value": value, "allow_connections": []string{conn2539}, "allow_personas": []string{}}); status/100 != 2 {
		t.Fatalf("storing a secret: %d", status)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, path, http.NoBody) })
	out := admin.got(base + "/secrets/usable?f.connection=" + conn2539 + "&q=" + name + "&sort=name")
	items := rows(t, out, "items")
	if len(items) != 1 || items[0]["placeholder"] != "{{secret:"+name+"}}" || !strings.Contains(asJSON(items[0]["connections"]), conn2539) {
		t.Fatalf("the secret is not offered: %v", out)
	}
	if strings.Contains(asJSON(out), value) {
		t.Error("the list holds a value")
	}
	if status, _ := connectAs(t, devAnalystKey).rest(http.MethodGet, base+"/secrets/usable", http.NoBody); status != http.StatusForbidden {
		t.Errorf("somebody who does not manage the application: %d, want 403", status)
	}
}
