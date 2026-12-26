//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3374: the diagram shows a site once, whatever number of its
// environments are parts, and says what its pages call or that this was not read.
//
// Wire forms: GET .../diagram takes version as a query string.

func TestIssue3374_ASiteIsOneBoxInTheDiagram(t *testing.T) {
	a := newEnvApp2709(t)
	a.admin.application(map[string]any{"command": "release", "application": a.name})
	d := diagram2540(t, a.admin, a.name, "?version=current")
	sites := []map[string]any{}
	for _, n := range asList(d["nodes"]) {
		if n["kind"] == "site" {
			sites = append(sites, n)
		}
	}
	if len(sites) != 1 || sites[0]["part"] != true {
		t.Fatalf("the site's boxes: %s", asJSON(sites))
	}
	if detail := asJSON(sites[0]["detail"]); !strings.Contains(detail, "dev") || !strings.Contains(detail, "prod") {
		t.Errorf("the box does not name its environments: %s", detail)
	}
}
