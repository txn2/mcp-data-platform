//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3488: the list of secrets says what needs each and what does not
// work, a name that is used and not stored is in it, and no answer holds a value.
//
// Wire forms: GET /api/v1/admin/secrets/list takes query strings; PUT .../{name} takes
// a JSON object with arrays of strings; POST .../bulk takes ids as an array of strings.

const secrets3488 = "/api/v1/admin/secrets"

// secret3488 stores a secret and deletes it afterwards.
func secret3488(t *testing.T, admin *client, with map[string]any) string {
	t.Helper()
	name := endpointName("acc-secret")
	if status, out := admin.based(http.MethodPut, secrets3488+"/"+name, "", with); status != http.StatusCreated {
		t.Fatalf("storing a secret: %d %v", status, out)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, secrets3488+"/"+name, http.NoBody) })
	return name
}

func TestIssue3488_TheListSaysWhatNeedsASecret(t *testing.T) {
	const value = "acceptance-value-3488"
	admin := connect(t)
	conn := createBareConnection(t, admin)
	stored := secret3488(t, admin, map[string]any{"value": value, "description": "Acceptance", "allow_connections": []string{conn}})
	waiting := secret3488(t, admin, map[string]any{"waiting": true, "allow_connections": []string{conn}})
	missing := endpointName("acc-missing")
	// Its draft fails at the call, since neither secret has a value, and it is
	// saved with a test of that failure (saveScript).
	source := `def handle(req):
    """Calls the connection with two secrets."""
    return platform.call("api_invoke_endpoint", {"connection": "` + conn + `", "method": "GET", "path": "/", "headers": {"X-A": "{{secret:` + waiting + `}}", "X-B": "{{secret:` + missing + `}}"}})
`
	id := saveEndpointScript(t, admin, endpointName("acc-3488"), source, sample2696)
	state := map[string]string{}
	for _, name := range []string{stored, waiting, missing} {
		out := admin.got(secrets3488 + "/list?q=" + name)
		if strings.Contains(asJSON(out), value) {
			t.Fatal("the list holds a value")
		}
		for _, s := range rows(t, out, "secrets") {
			if s["name"] == name {
				state[name] = asString(s["state"])
			}
		}
	}
	if state[stored] != "not_used" || state[waiting] != "waiting" || state[missing] != "not_stored" {
		t.Errorf("the states: %v (automation %s)", state, id)
	}
	if status, out := admin.based(http.MethodPost, secrets3488+"/bulk", "", map[string]any{"action": "delete", "ids": []string{stored, missing}}); status != http.StatusOK ||
		!strings.Contains(asJSON(out["applied"]), stored) || !strings.Contains(asJSON(out["skipped"]), missing) {
		t.Errorf("deleting several: %d %v", status, out)
	}
	onlyAdministrators(t, secrets3488+"/list")
}
