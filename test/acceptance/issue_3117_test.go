//go:build integration

package acceptance

import (
	"regexp"
	"strings"
	"testing"
)

// Acceptance for #3117: a save of an application's script adding
// schema-qualified names on three lines is refused once, naming every line,
// and validate on the same source reports all three; a script with none
// saves.
//
// Wire forms: manage_script takes command, name and source as strings.

func TestIssue3117_OneRefusalNamesEveryQualifiedName(t *testing.T) {
	s := newSchemaApp2709(t)
	name := s.endpoint(t, "3117", "SELECT count(*) AS n FROM invoices")
	src := sqlEndpoint2709(
		"SELECT count(*) AS n FROM "+s.schema+".invoices",
		"SELECT count(*) AS n FROM "+s.schema+".refunds",
		"SELECT count(*) AS n FROM "+s.schema+".notes",
	) + draftMain(sample2696)

	_, text := s.admin.callRaw2539("manage_script", map[string]any{"command": "update", "name": name, "source": src})
	if strings.Contains(text, `"status":"updated"`) {
		t.Fatalf("an edit adding three schema-qualified names was saved: %s", firstRunes(text, 400))
	}
	lines := regexp.MustCompile(`line \d+ names `+regexp.QuoteMeta(s.schema)+`\.(\w+) \(write (\w+)\)`).FindAllStringSubmatch(text, -1)
	if !strings.Contains(text, "3 names carry the application's schema") || len(lines) != 3 {
		t.Fatalf("the refusal does not name all three lines: %s", firstRunes(text, 800))
	}
	for i, table := range []string{"invoices", "refunds", "notes"} {
		if lines[i][1] != table || lines[i][2] != table {
			t.Errorf("name %d of the refusal is %q, want %s", i+1, lines[i][0], table)
		}
	}

	checked := s.admin.call("manage_script", map[string]any{"command": "validate", "name": name, "source": src})
	refusal, _ := checked["save_refusal"].(string)
	if n := len(regexp.MustCompile(`line \d+ names `+regexp.QuoteMeta(s.schema)+`\.`).FindAllString(refusal, -1)); n != 3 {
		t.Errorf("validate reports %d of the three names: %v", n, checked)
	}

	// An edit naming none saves as before.
	s.admin.saveEdit(map[string]any{"command": "update", "name": name, "source": sqlEndpoint2709(
		"SELECT count(*) AS n FROM invoices", "SELECT 1 AS one") + draftMain(sample2696)}, nil)
}
