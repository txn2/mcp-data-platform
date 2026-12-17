//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3107: IN (:name) and IN :name bound to a list run and
// return the same rows on the query engine; a single value inside IN (:name)
// and an empty list behave as before in both forms.
//
// Wire forms: manage_script takes command, name and source as strings. The
// bound values are a list of strings, an empty list and a string in the
// script source, passed to platform.query as params.

// regions3107 runs one draft filtering three regions by the clause given,
// bound to value, and returns the run's answer.
func regions3107(c *client, clause, value string) map[string]any {
	return draft2428(c, "acceptance-3107", `
def main():
    """Prints the regions the clause keeps."""
    res = platform.query("SELECT r FROM (VALUES 'west', 'north', 'south') AS t(r) WHERE r `+clause+` ORDER BY r",
        connection = "acme", params = {"regions": `+value+`})
    print(",".join([row["r"] for row in res["rows"]]))
`, false)
}

func log3107(t *testing.T, ran map[string]any) string {
	t.Helper()
	if ran["status"] != "succeeded" {
		t.Fatalf("the draft failed: %v", ran)
	}
	log, _ := ran["log"].(string)
	return strings.TrimSpace(log)
}

func TestIssue3107_BothInFormsReturnTheSameRows(t *testing.T) {
	c := connect(t)
	pair := `["west", "north"]`
	wrapped := log3107(t, regions3107(c, "IN (:regions)", pair))
	bare := log3107(t, regions3107(c, "IN :regions", pair))
	if wrapped != "north,west" || bare != wrapped {
		t.Errorf("IN (:regions) answered %q and IN :regions %q, want north,west for both", wrapped, bare)
	}
}

func TestIssue3107_ASingleValueInsideInIsUnchanged(t *testing.T) {
	c := connect(t)
	if got := log3107(t, regions3107(c, "IN (:regions)", `"south"`)); got != "south" {
		t.Errorf("IN (:region) with one value answered %q, want south", got)
	}
}

func TestIssue3107_AnEmptyListIsAnsweredTheSameInBothForms(t *testing.T) {
	c := connect(t)
	wrapped := regions3107(c, "IN (:regions)", `[]`)
	bare := regions3107(c, "IN :regions", `[]`)
	for form, ran := range map[string]map[string]any{"IN (:regions)": wrapped, "IN :regions": bare} {
		if ran["status"] == "succeeded" || !strings.Contains(asJSON(ran), "an empty list has no SQL literal form") {
			t.Errorf("%s with an empty list: %v", form, ran)
		}
	}
}
