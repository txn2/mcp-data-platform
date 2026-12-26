//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3543: Turn off on an endpoint's page stops the endpoint
// answering and Turn on starts it again, checked at the endpoint's address.
// The id the page's switch sends is the vitest case of
// ui/src/pages/automations/endpoints/endpoints.test.tsx; this criterion reads that
// id where the page reads it and sends it to the route the page calls.
//
// Wire forms: GET /api/v1/admin/endpoints/{name} takes range in the query;
// POST /api/v1/portal/handlers/{id}/disable and /enable take no body.

func TestIssue3543_TheEndpointPagesSwitchStopsAndStartsItsAddress(t *testing.T) {
	c := connect(t)
	name := endpointName("acc-3543")
	script := saveEndpointScript(t, c, name, app2411Handler(1), `{"params": {}, "caller": None}`)
	bindEndpoint(t, c, name, "", map[string]any{
		"endpoint": name, "methods": []string{"GET"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"},
	})
	answers := func() int {
		return endpointRequest(t, c.base, http.MethodGet, "/endpoints/"+name+"/", bearer(c.apiKey), "").status
	}
	if got := answers(); got != http.StatusOK {
		t.Fatalf("the endpoint answered %d before anything was turned off", got)
	}
	status, page := c.rest(http.MethodGet, "/api/v1/admin/endpoints/"+name+"?range=day", http.NoBody)
	id := endpointID3543(page)
	if status != http.StatusOK || id == "" || id == script {
		t.Fatalf("the endpoint's page names no endpoint of its own: %d id %q, script %q", status, id, script)
	}
	for _, step := range []struct {
		do   string
		want bool
	}{{"disable", false}, {"enable", true}} {
		if status, out := c.rest(http.MethodPost, "/api/v1/portal/handlers/"+id+"/"+step.do, http.NoBody); status != http.StatusOK {
			t.Fatalf("%s with the page's id: %d %v", step.do, status, out)
		}
		pollUntil(t, "the address after "+step.do, channelWait, func() (bool, string) {
			got := answers()
			return (got == http.StatusOK) == step.want, http.StatusText(got)
		})
	}
}

// endpointID3543 is the endpoint's id as its page reads it.
func endpointID3543(page map[string]any) string {
	if e, ok := page["endpoint"].(map[string]any); ok {
		return asString(e["id"])
	}
	return asString(page["id"])
}
