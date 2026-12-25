//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3490: the Webhooks list says of every source whether it
// works and why not, and turns one on and off; the refused requests are listed
// with their reasons.
//
// Wire forms: the lists take a query of strings; enabled and silence take one
// JSON object, minutes as a number and as null. A request is sent as JSON and
// as a form.

func TestIssue3490_TheListAndTheRefusedRequests(t *testing.T) {
	c := connect(t)
	good, bad := issue1870Name("acc3490-good"), issue1870Name("acc3490-bad")
	for _, name := range []string{good, bad} {
		issue1870Create(t, c, issue1870HMAC(name, "secret-of-3490", map[string]any{"key_path": "$.id"}))
	}
	for _, form := range issue1870Forms {
		issue1870Signed(t, good, "secret-of-3490", form.contentType, form.encode(`{"id":"`+form.name+`"}`))
		issue1870Signed(t, bad, "another-secret", form.contentType, form.encode(`{"id":"`+form.name+`"}`))
	}
	var item, wrong map[string]any
	waitFor(t, "the counts of both sources", func() (bool, string) {
		item = itemNamed(rows(t, c.got(adminWebhooks+"list?q="+good), "items"), good)
		wrong = itemNamed(rows(t, c.got(adminWebhooks+"list?q="+bad), "items"), bad)
		return item["accepted_24h"] == float64(2) && wrong["refused_24h"] == float64(2), asJSONString(t, []any{item, wrong})
	})
	if item["kind"] != "http" || item["refused_24h"] != float64(0) || item["problem"] != nil {
		t.Errorf("the source that works: %v", item)
	}
	if asMap(wrong["problem"])["kind"] != "all_refused" || asMap(wrong["refused_most"])["outcome"] != "unauthorized" {
		t.Errorf("the source that refuses everything: %v", wrong)
	}
	refused := c.got(adminWebhooks + "refused?f.source=" + bad + "&f.at=1h")
	if asMap(refused["totals"])["unauthorized"] != float64(2) || rows(t, refused, "items")[0]["reason"] == "" {
		t.Errorf("the refused requests: %v", refused)
	}
	for _, sort := range []string{"state", "name", "last_event", "accepted", "refused", "answered", "silent_after", "bytes"} {
		c.got(adminWebhooks + "list?sort=" + sort)
	}
	onlyAdministrators(t, adminWebhooks+"list", adminWebhooks+"refused")
}

func TestIssue3490_ASourceIsTurnedOffAndOn(t *testing.T) {
	c := connect(t)
	name := issue1870Name("acc3490-switch")
	issue1870Create(t, c, issue1870HMAC(name, "secret-of-3490", nil))
	path := adminWebhooks + "sources/" + name
	put := func(route string, body map[string]any) map[string]any {
		status, out := c.rest(http.MethodPut, path+route, jsonBody(t, body))
		if status != http.StatusOK {
			t.Fatalf("PUT %s: %d %v", route, status, out)
		}
		return out
	}
	if out := put("/enabled", map[string]any{"enabled": false}); out["state"] != "off" {
		t.Errorf("turned off: %v", out)
	}
	waitFor(t, "the address to be closed", func() (bool, string) {
		res, body := issue1870Signed(t, name, "secret-of-3490", "application/json", []byte(`{"id":"1"}`))
		return res.StatusCode == http.StatusNotFound, body
	})
	put("/enabled", map[string]any{"enabled": true})
	waitFor(t, "the address to be open with its stored secret", func() (bool, string) {
		res, body := issue1870Signed(t, name, "secret-of-3490", "application/json", []byte(`{"id":"1"}`))
		return res.StatusCode == http.StatusAccepted, body
	})
	recorded(t, "webhook_source_enabled", name, "secret-of-3490")

	if out := put("/silence", map[string]any{"minutes": 30}); out["silent_after_minutes"] != float64(30) || asMap(out["before"])["minutes"] != nil {
		t.Errorf("silent after 30 minutes: %v", out)
	}
	if out := put("/silence", map[string]any{"minutes": nil}); out["silent_own"] != false || asMap(out["before"])["minutes"] != float64(30) {
		t.Errorf("back to the usual: %v", out)
	}
}
