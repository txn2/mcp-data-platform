//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3761: the words an agent reads say that news about a work
// item goes in a comment, and not in its text. There is nothing to see in the
// portal: a person there writes a comment in the box for one.
//
// Wire forms: manage_project takes command and about as strings; fetch takes
// reference as a string.

func TestIssue3761_TheHelpSaysWhereNewsGoes(t *testing.T) {
	c := connect(t)
	for about, want := range map[string]string{
		"work_update": "news about the work is a comment (comment_add)",
		"epic_update": "news about the work is a comment (comment_add)",
		"comment_add": "News about the work goes here, and not in its text",
	} {
		if said := asJSON(c.call("manage_project", map[string]any{"command": "help", "about": about})); !strings.Contains(said, want) {
			t.Errorf("help about %s does not say %q: %s", about, want, said)
		}
	}
}

func TestIssue3761_ThePageSaysIt(t *testing.T) {
	c := connect(t)
	said := asJSON(c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-projects-and-attributes", "purpose": "Acceptance #3761: where news goes."}))
	if want := "News about the work is a comment, and not a change of `text`"; !strings.Contains(said, want) {
		t.Errorf("the page does not say %q", want)
	}
}
