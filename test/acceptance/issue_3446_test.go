//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3446: before the Agent instructions are saved, the page says what is
// wrong with them, and shows the rules the platform adds itself.
//
// Wire forms: the routes take strings in the address and one JSON object. No
// parameter admits a second form.

func TestIssue3446_TheInstructionsAreCheckedBeforeTheyAreSaved(t *testing.T) {
	c := connect(t)
	const page = "/api/v1/admin/texts/instructions"
	before := c.got(page)
	if before["baseline"] == "" || len(rows(t, before, "rules")) == 0 || before["max_bytes"] == nil {
		t.Errorf("the page reads %v", before)
	}
	status, out := c.based(http.MethodPost, page+"/check", "", map[string]any{"value": "Call trino_no_such_tool first."})
	if status != http.StatusOK {
		t.Fatalf("checking: %d %v", status, out)
	}
	if unknown := rows(t, out, "unknown_tools"); len(unknown) != 1 || unknown[0]["name"] != "trino_no_such_tool" {
		t.Errorf("tools that do not exist: %v", unknown)
	}
	if _, out = c.based(http.MethodPost, page+"/check", "", map[string]any{"value": strings.Repeat("a", 40000)}); out["too_long"] == nil {
		t.Errorf("a text over the limit: %v", out)
	}
	if after := c.got(page); after["value"] != before["value"] || after["version"] != before["version"] {
		t.Error("checking saved the text")
	}
	onlyAdministrators(t, page, page+"/versions")
}
