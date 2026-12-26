//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Issue #3630: an automation opens on its flow, readable without its code.
//
// Wire forms: addresses only. No
// parameter admits a second form.

// source3630 has an author's own words on one step and none on the others.
const source3630 = `def main():
    """Lists the connections and says how many there are."""
    where = platform.environment()
    before = run.state.get("where", "")
    # Asks which systems there are.
    platform.call("list_connections", {})
    platform.save_state({"where": where, "before": before})
`

// TestIssue3630_StepsAreInTheAuthorsWords: a step carries the comment above it,
// one without a comment a plain sentence, and what only reads the environment
// is no step.
func TestIssue3630_StepsAreInTheAuthorsWords(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, _ := c.automation("acc3630", source3630, nil, nil)
	graph := c.got(automationsAPI + "/" + id + "/versions/1/graph")

	said := []string{}
	for _, n := range rows(t, asMap(graph["structure"]), "nodes") {
		if caption, _ := n["caption"].(string); caption != "" {
			said = append(said, caption)
		}
	}
	if !strings.Contains(strings.Join(said, "\n"), "Asks which systems there are") {
		t.Errorf("no step has the words of its comment: %v", said)
	}
	names, _ := graph["step_names"].(map[string]any)
	if len(names) == 0 {
		t.Fatalf("the steps have no names: %v", graph)
	}
	words := []string{}
	for step, name := range names {
		text, _ := asMap(name)["name"].(string)
		words = append(words, text)
		if text == "" || strings.Contains(text, "platform.") {
			t.Errorf("step %s is called %q, which is code and not a sentence", step, text)
		}
	}
	if !strings.Contains(strings.Join(words, "\n"), "Saves values for the next run") {
		t.Errorf("no step says that it saves values for the next run: %v", words)
	}
}
