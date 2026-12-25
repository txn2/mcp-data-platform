//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3494: the page of a source of posted requests says what it
// holds, which automations it starts, and where it stands in the list.
//
// Wire forms: the page takes a query of strings. A request is sent as JSON and
// as a form.

func TestIssue3494_ASourcesPage(t *testing.T) {
	c := connect(t)
	name := issue1870Name("acc3494")
	issue1870Create(t, c, issue1870HMAC(name, "secret-of-3494", nil))
	id, _ := c.automation("acc3494", echo2408, nil, nil)
	c.starts(id, map[string]any{"kind": "webhook", "event_source": name})
	for _, form := range issue1870Forms {
		if res, body := issue1870Signed(t, name, "secret-of-3494", form.contentType, form.encode(`{"id":"`+form.name+`"}`)); res.StatusCode != http.StatusAccepted {
			t.Fatalf("a request: %d %s", res.StatusCode, body)
		}
	}
	path := adminWebhooks + "sources/" + name + "/page"
	var page map[string]any
	waitFor(t, "both events on the page, and how long they waited", func() (bool, string) {
		page = c.got(path + "?q=" + name)
		return page["events"] == float64(2) && page["state"] == "receiving" && page["answered_ms"] != nil, asJSONString(t, page)
	})
	if page["bytes"] == float64(0) || page["last_event_at"] == nil {
		t.Errorf("what it holds: %v", page)
	}
	if started := listIn(page["automations"]); len(started) != 1 || asMap(started[0])["id"] != id {
		t.Errorf("the automations it starts: %v", page["automations"])
	}
	if place := asMap(page["place"]); place["position"] != float64(1) || place["total"] != float64(1) {
		t.Errorf("place: %v", place)
	}
	onlyAdministrators(t, path)
}
