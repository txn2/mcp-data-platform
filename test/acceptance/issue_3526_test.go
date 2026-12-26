//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3526: the preview of how several personas add up names the tools each
// person gains and loses.
//
// Wire forms: GET /api/v1/admin/settings/personas/preview takes combine as a string.

func TestIssue3526_WhatEachPersonGainsByName(t *testing.T) {
	c := connect(t)
	for _, combine := range []string{"all", "priority"} {
		out := c.got("/api/v1/admin/settings/personas/preview?combine=" + combine)
		if _, ok := out["more"].(float64); !ok {
			t.Errorf("%s does not say how many people get more: %v", combine, out)
		}
		for _, change := range rows(t, out, "changes") {
			names, _ := change["gains_tool_names"].([]any)
			if float64(len(names)) != change["gains_tools"] {
				t.Errorf("%v gains %v tools and %d are named", change["email"], change["gains_tools"], len(names))
			}
			if _, ok := change["then"].([]any); !ok {
				t.Errorf("%v does not say which personas count: %v", change["email"], change)
			}
		}
	}
}
