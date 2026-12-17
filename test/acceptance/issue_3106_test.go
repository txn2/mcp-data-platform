//go:build integration

package acceptance

import (
	"fmt"
	"testing"
	"time"
)

// Acceptance for #3106: validate leaves out formatted_source unless verbose,
// as a refused save does.
//
// Wire forms: manage_script takes command, name and source as strings;
// verbose is a boolean, sent true, sent false and omitted.

func TestIssue3106_ValidateLeavesTheSourceOutUnlessVerbose(t *testing.T) {
	c := connect(t)
	name := fmt.Sprintf("acc-3106-%d", time.Now().UnixNano())
	for _, args := range []map[string]any{
		{"command": "validate", "name": name, "source": untidy1937},
		{"command": "validate", "name": name, "source": untidy1937, "verbose": false},
	} {
		out := c.call("manage_script", args)
		if _, held := out["findings"]; !held {
			t.Errorf("validate %v answered no findings: %v", args["verbose"], out)
		}
		if _, echoed := out["formatted_source"]; echoed {
			t.Errorf("validate with verbose %v returned formatted_source", args["verbose"])
		}
	}
	verbose := c.call("manage_script", map[string]any{"command": "validate", "name": name, "source": untidy1937, "verbose": true})
	if verbose["formatted_source"] != tidy1937 {
		t.Errorf("validate verbose=true formatted_source:\n%v", verbose["formatted_source"])
	}
}

func TestIssue3106_ARefusedCreateIsAnsweredAsBefore(t *testing.T) {
	c := connect(t)
	name := fmt.Sprintf("acc-3106-refused-%d", time.Now().UnixNano())
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	// The source has no test, so the gates refuse it.
	source := "def main():\n    \"\"\"Prints one.\"\"\"\n    print(1)\n"
	refused := c.call("manage_script", map[string]any{"command": "create", "name": name, "description": "Acceptance #3106: prints one.", "source": source})
	if refused["status"] == "created" {
		t.Fatalf("the create was not refused: %v", refused)
	}
	if _, echoed := refused["formatted_source"]; echoed {
		t.Errorf("a refused create echoed the source without verbose")
	}
	again := fmt.Sprintf("acc-3106-verbose-%d", time.Now().UnixNano())
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": again}) })
	verbose := c.call("manage_script", map[string]any{"command": "create", "name": again, "description": "Acceptance #3106: prints one.", "source": source, "verbose": true})
	if verbose["formatted_source"] != source {
		t.Errorf("a refused create with verbose did not return the formatted source: %v", verbose)
	}
}
