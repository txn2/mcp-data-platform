//go:build integration

package acceptance

import (
	"net/url"
	"testing"
)

// Acceptance for #3330: everything with one attribute value is one list with a number
// for each kind, work items among them, each with its owner and the day it changed; and
// the values in use are listed with how many things the reader can open.
//
// Wire forms: GET /api/v1/portal/attribute-work/list takes attr, q, sort and f.kind in
// the query, GET .../attribute-values-in-use and .../attribute-labels-in-use take
// attribute.

func TestIssue3330_EverythingWithAValueAndTheValuesInUse(t *testing.T) {
	w := newWork3156(t)
	w.lead.call("manage_project", map[string]any{"command": "work_create", "project": w.a, "title": "Order the tills"})
	at := "/api/v1/portal/attribute-work/list?attr=" + url.QueryEscape(w.at("billing-code")+":is:"+w.code)
	page := w.lead.got(at)
	if count3315(page, "kind", "work_item") != 1 || count3315(page, "kind", "epic") < 1 || count3315(page, "kind", "project") != 2 {
		t.Errorf("the numbers of the kinds: %v", page["filters"])
	}
	for _, p := range rows(t, w.lead.got(at+"&f.kind=project"), "items") {
		facts := asMap(p["facts"])
		if facts["owner"] == nil || facts["updated_at"] == nil {
			t.Errorf("a project without its owner or day: %v", p)
		}
	}
	of := func(c *client) map[string]int {
		counts := map[string]int{}
		for _, v := range rows(t, c.got("/api/v1/portal/attribute-values-in-use?attribute="+url.QueryEscape(w.at("billing-code"))), "items") {
			counts[asString(v["text"])] = number2588(v["count"])
		}
		return counts
	}
	if got := of(w.lead); got[w.code] < 5 || got["GLOBEX-"+w.stamp] < 2 {
		t.Errorf("the values in use: %v", got)
	}
	if got := of(w.outsider); len(got) != 0 {
		t.Errorf("someone on no team is shown values: %v", got)
	}
}
