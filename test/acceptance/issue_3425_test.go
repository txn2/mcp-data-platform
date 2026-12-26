//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3425: one operation, and a real call of it.
//
// Wire forms: body is sent as an object and as a string of JSON, the two forms
// a person's values take; the rest are objects of strings. with_values of
// .../calls/{id}/promote is a boolean, sent as true, as false and left out.

// TestIssue3425_ACallIsSentAndNeverShowsTheCredential.
func TestIssue3425_ACallIsSentAndNeverShowsTheCredential(t *testing.T) {
	peer := connectAs(t, devPeerAPIKey)
	path := "/api/v1/apis/" + fixtureService(t, connect(t)) + "/operations/"
	page := peer.got(path + "echo/detail")
	if under(page, "body", "as") != "json" || under(page, "body", "required") != true || page["reads"] != false {
		t.Fatalf("the operation's page: %v", page)
	}
	if strings.Contains(asJSON(page), issue1592FixtureKey) {
		t.Error("the page holds the connection's key")
	}
	out := peer.does(http.StatusOK, http.MethodPost, path+"whoami/try", "", map[string]any{})
	if out["outcome"] != "answered" || out["status"] != float64(http.StatusOK) || out["took_ms"] == nil {
		t.Fatalf("the call: %v", out)
	}
	if strings.Contains(asJSON(out), issue1592FixtureKey) || out["headers"] != nil || out["request"] != nil {
		t.Error("the answer shows more than the service's answer")
	}
}

// TestIssue3425_ABodyIsSentInBothForms with one result.
func TestIssue3425_ABodyIsSentInBothForms(t *testing.T) {
	peer := connectAs(t, devPeerAPIKey)
	path := "/api/v1/apis/" + fixtureService(t, connect(t)) + "/operations/echo/try"
	for form, body := range map[string]any{"an object": map[string]any{"text": "hello"}, "a string of JSON": `{"text":"hello"}`} {
		if out := peer.does(http.StatusOK, http.MethodPost, path, "", map[string]any{"body": body}); out["outcome"] != "answered" || !strings.Contains(asJSON(out["body"]), "hello") {
			t.Errorf("%s: %v", form, out)
		}
	}
}

// TestIssue3425_APersonaWithoutTheToolSendsNothing.
func TestIssue3425_APersonaWithoutTheToolSendsNothing(t *testing.T) {
	path := "/api/v1/apis/" + fixtureService(t, connect(t)) + "/operations/whoami/try"
	status, out := restOnly(t, baseURL(), reporterKey1892).based(http.MethodPost, path, "", map[string]any{})
	if status == http.StatusOK && out["outcome"] != "refused" {
		t.Errorf("a persona without the tool: %v", out)
	}
}

// TestIssue3425_AProvenCallShowsItsValuesOnlyWhenAsked: the page of the
// operation and api_discover have what a call made by its path was sent only
// when the person who publishes it says so.
func TestIssue3425_AProvenCallShowsItsValuesOnlyWhenAsked(t *testing.T) {
	admin, c := connect(t), connectAs(t, devOwnerAPIKey)
	const doc = `{"openapi":"3.0.3","info":{"title":"Fixture","version":"1"},"paths":{"/v1/fixed/{key}":{"get":{"operationId":"readFixed","summary":"Read a text","parameters":[{"name":"key","in":"path","required":true,"schema":{"type":"string"}}],"responses":{"200":{"description":"ok"}}}}}}`
	service := admin.serviceMade(asString(admin.catalogMade(nonce("acc3425"), "1", doc)["id"]))
	const purpose = "Reading the text of one customer"
	value := "customer-" + strings.ToLower(unique1579())
	c.call("api_invoke_endpoint", map[string]any{"connection": service, "method": "GET", "path": "/v1/fixed/" + value, "purpose": purpose})
	var id string
	waitFor(t, "the call in the list", func() (bool, string) {
		out := c.got("/api/v1/portal/calls/list?f.kind=api&f.at=24h&f.connection=" + service)
		if items := rows(t, out, "items"); len(items) == 1 {
			id = asString(items[0]["id"])
		}
		return id != "", fmt.Sprint(out)
	})
	madeFrom3314(t, c, id)
	own := "/api/v1/portal/calls/" + id
	waitFor(t, "the call to wait for review", func() (bool, string) {
		page := c.got(own + "/page")
		return page["review"] == "waiting", asJSON(page)
	})
	operation := "/api/v1/apis/" + service + "/operations/readFixed/detail"
	for _, tc := range []struct {
		body  map[string]any
		shown bool
	}{{map[string]any{}, false}, {map[string]any{"with_values": false}, false}, {map[string]any{"with_values": true}, true}} {
		c.does(http.StatusOK, http.MethodPost, own+"/promote", "", tc.body)
		saved := rows(t, c.got(operation), "saved")
		if len(saved) != 1 || saved[0]["name"] != purpose {
			t.Fatalf("published with %v: %v", tc.body, saved)
		}
		if got := under(saved[0], "values", "path_params"); tc.shown != (asMap(got)["key"] == value) {
			t.Errorf("published with %v the page shows %v", tc.body, got)
		}
		found := asJSON(c.call("api_discover", map[string]any{"connection": service, "operation_id": "readFixed"}))
		if !strings.Contains(found, "saved_examples") {
			t.Errorf("api_discover has no example: %s", found)
		}
		if !tc.shown && strings.Contains(asJSON(saved)+found, value) {
			t.Errorf("published with %v the value is shown: %v %s", tc.body, saved, found)
		}
		c.does(http.StatusOK, http.MethodPost, own+"/unpublish", "", nil)
	}
}
