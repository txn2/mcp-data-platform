//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3247: every manage_resource get that finds a file answers
// the same top-level reference, however the file was named: by path and
// filename, by its mcp:resource reference, or by its mcp:// address. A get of
// an address nothing is filed at answers found false and no reference. A
// script reading the answer through platform.call sees the same field.
//
// Nothing changes on a portal screen: the reference is a field of the tool's
// answer, which no page shows.
//
// Wire forms: manage_resource's action, path, filename, reference, content and
// content_type are typed strings in the tool's schema, so each admits one JSON
// form and is sent as a literal string. manage_script's command, name and
// source are strings, sent as literal strings.

// file3247 creates one text file in the caller's library and returns the
// answer create gave.
func file3247(t *testing.T, c *client, path, filename string) map[string]any {
	t.Helper()
	created := c.call("manage_resource", map[string]any{
		"action": "create", "path": path, "filename": filename,
		"display_name": "Acceptance 3247 " + filename,
		"content":      "region,units\nnorth,41\n",
		"content_type": "text/csv",
		"description":  "Acceptance #3247: a file looked up by its address.",
	})
	ref, _ := created["reference"].(string)
	if ref == "" {
		t.Fatalf("create answered no reference: %v", created)
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref, "force": true})
	})
	return created
}

// TestIssue3247_GetByAddressAnswersTheReferenceCreateGave: after create path
// filename, get by the same path and filename answers found true and the same
// reference.
func TestIssue3247_GetByAddressAnswersTheReferenceCreateGave(t *testing.T) {
	c := connect(t)
	path := fmt.Sprintf("acceptance-3247-%d", time.Now().UnixNano()%1_000_000_000)
	created := file3247(t, c, path, "summary.csv")

	got := c.call("manage_resource", map[string]any{"action": "get", "path": path, "filename": "summary.csv"})
	if got["found"] != true {
		t.Fatalf("get by address did not find the file create filed: %v", got)
	}
	if got["reference"] != created["reference"] {
		t.Fatalf("get by address answered reference %v, create answered %v", got["reference"], created["reference"])
	}
}

// TestIssue3247_EveryWayOfNamingAFileAnswersTheSameFields: get by reference
// and get by the file's URI answer the same top-level fields as get by path
// and filename.
func TestIssue3247_EveryWayOfNamingAFileAnswersTheSameFields(t *testing.T) {
	c := connect(t)
	path := fmt.Sprintf("acceptance-3247-%d", time.Now().UnixNano()%1_000_000_000)
	created := file3247(t, c, path, "summary.csv")
	uri, _ := created["uri"].(string)
	if uri == "" {
		t.Fatalf("create answered no uri: %v", created)
	}

	answers := map[string]map[string]any{
		"address":   c.call("manage_resource", map[string]any{"action": "get", "path": path, "filename": "summary.csv"}),
		"reference": c.call("manage_resource", map[string]any{"action": "get", "reference": created["reference"]}),
		"uri":       c.call("manage_resource", map[string]any{"action": "get", "reference": uri}),
	}
	for how, got := range answers {
		for _, key := range []string{"found", "uri", "reference", "resource"} {
			if _, ok := got[key]; !ok {
				t.Errorf("get by %s answered no top-level %q: %v", how, key, got)
			}
		}
		if got["reference"] != created["reference"] || got["uri"] != uri {
			t.Errorf("get by %s answered reference %v uri %v, want %v %v", how, got["reference"], got["uri"], created["reference"], uri)
		}
	}
}

// TestIssue3247_AnEmptyAddressAnswersNoReference: get of an address nothing is
// filed at answers found false with no reference.
func TestIssue3247_AnEmptyAddressAnswersNoReference(t *testing.T) {
	c := connect(t)
	path := fmt.Sprintf("acceptance-3247-%d", time.Now().UnixNano()%1_000_000_000)
	got := c.call("manage_resource", map[string]any{"action": "get", "path": path, "filename": "absent.csv"})
	if got["found"] == true {
		t.Fatalf("get of an empty address found something: %v", got)
	}
	if ref, ok := got["reference"]; ok && ref != "" {
		t.Fatalf("get of an empty address answered reference %v", ref)
	}
}

// TestIssue3247_AScriptReadsTheReferenceThroughPlatformCall: a script that
// looks a file up by its address through platform.call reads the reference
// from the answer, the same one create gave.
func TestIssue3247_AScriptReadsTheReferenceThroughPlatformCall(t *testing.T) {
	c := connect(t)
	path := fmt.Sprintf("acceptance-3247-%d", time.Now().UnixNano()%1_000_000_000)
	created := file3247(t, c, path, "summary.csv")
	source := `
def main():
    """Looks a file up by its address and prints the reference the answer carries."""
    got = platform.call("manage_resource", {"action": "get", "path": "` + path + `", "filename": "summary.csv"})
    print("reference=" + got["reference"])
`
	ran := c.call("manage_script", map[string]any{
		"command": "run_draft", "name": "acceptance-3247-" + path, "source": source,
	})
	var log strings.Builder
	switch l := ran["log"].(type) {
	case string:
		log.WriteString(l)
	case []any:
		for _, line := range l {
			log.WriteString(fmt.Sprint(line))
			log.WriteString("\n")
		}
	}
	want := "reference=" + fmt.Sprint(created["reference"])
	if !strings.Contains(log.String(), want) {
		t.Fatalf("the draft did not read the reference through platform.call (want %q): %v", want, ran)
	}
}
