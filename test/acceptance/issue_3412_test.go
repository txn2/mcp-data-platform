//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3412: the webhook form.
//
// Wire forms: query strings; a handler is a JSON object of strings. No
// parameter admits a second form.

// TestIssue3412_ASourceIsChosenByWhatItIs: a form by its name, with its events
// and the last one as the code gets it. Only those who may choose it.
func TestIssue3412_ASourceIsChosenByWhatItIs(t *testing.T) {
	admin, owner := connect(t), connectAs(t, devOwnerAPIKey)
	name, _ := bindForm(t, admin, "acc-3412", formFields, map[string]any{"auth_mode": "public"})
	mine, _ := admin.automation("acc3412", "def main():\n    \"\"\"Takes an event.\"\"\"\n    platform.result({\"event\": run.event != None})\n", nil, nil)
	shown := showForm(t, admin.base, name, "t=x", nil)
	shown.waitToFill()
	if status, out := submitForm(t, admin.base, name, shown.fields(map[string]string{"email": "dana@example.com", "message": "The last one."}), true, nil); status != http.StatusOK {
		t.Fatalf("sending the form: %d %v", status, out)
	}
	sources := automationsAPI + "/" + mine + "/event-sources/"
	var row map[string]any
	awaited(t, "the event is counted", func() bool {
		row = named(rows(t, admin.got(sources+"list?f.kind=form&q="+name), "items"), "name", "form-"+name)
		n, _ := row["events"].(float64)
		return n >= 1
	})
	if row["enabled"] != true || row["last_at"] == nil {
		t.Errorf("the source reads %v", row)
	}
	var last map[string]any
	awaited(t, "the last event can be read", func() bool {
		var status int
		status, last = admin.rest(http.MethodGet, sources+"form-"+name+"/last", http.NoBody)
		return status == http.StatusOK
	})
	if under(last, "event", "payload", "values", "message") != "The last one." || under(last, "event", "source") != "form-"+name {
		t.Errorf("the last event is %v", last)
	}

	h := admin.starts(mine, map[string]any{"kind": "webhook", "event_source": "form-" + name})
	if under(h, "source", "kind") != "form" || under(h, "source", "enabled") != true || under(h, "source", "waiting") != float64(0) {
		t.Errorf("the webhook reads %v", h)
	}
	other, _ := owner.automation("acc3412", regionReport, nil, nil)
	theirs := automationsAPI + "/" + other + "/event-sources/"
	if list := rows(t, owner.got(theirs+"list?q="+name), "items"); len(list) != 0 {
		t.Errorf("a member is offered a source that is not theirs: %v", list)
	}
	if status, _ := owner.rest(http.MethodGet, theirs+"form-"+name+"/last", http.NoBody); status != http.StatusNotFound {
		t.Errorf("a member reads its last event: %d", status)
	}
}
