//go:build integration

package acceptance

import (
	"encoding/json"
	"strings"
	"testing"
)

// Acceptance for #3154: manage_resource points to in-place edits of a text
// file (its own patch, locate and get_content, since #3692), and the script
// contract's source_ref paragraph gives the file-once, patch, pass-source_ref
// loop.
//
// Wire forms: tools/list takes no params; manage_script takes command as a
// string, sent as literal tools/call params, the only form its schema admits.

// TestIssue3154_ManageResourceNamesInPlaceEdits: the description and the
// action parameter name its own patch, and the description names locate
// and get_content.
func TestIssue3154_ManageResourceNamesInPlaceEdits(t *testing.T) {
	c := connect(t)
	for _, tool := range c.tools() {
		if tool.Name != "manage_resource" {
			continue
		}
		for _, want := range []string{"patch it by reference", "locate", "get_content"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("manage_resource's description does not name %s", want)
			}
		}
		schema, _ := json.Marshal(tool.InputSchema)
		if !strings.Contains(string(schema), "to change part of a text file, use patch") {
			t.Errorf("manage_resource's action parameter does not point to patch")
		}
		return
	}
	t.Fatal("tools/list has no manage_resource")
}

// TestIssue3154_ScriptContractGivesTheSourceRefLoop: manage_script help's
// source_ref text files a draft once, patches it and passes source_ref.
func TestIssue3154_ScriptContractGivesTheSourceRefLoop(t *testing.T) {
	c := connect(t)
	help := c.call("manage_script", map[string]any{"command": "help"})
	var flat string
	for _, v := range help {
		if s, ok := v.(string); ok {
			flat += " " + strings.Join(strings.Fields(s), " ")
		}
	}
	if !strings.Contains(flat, "file a draft once with manage_resource, edit it with its patch, then pass source_ref") {
		t.Errorf("the contract's source_ref text does not give the loop: %s", firstRunes(flat, 200))
	}
}
