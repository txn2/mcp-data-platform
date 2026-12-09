//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2939: an automation changes data in a mounted folder and
// never releases, and an agent is told so where it would otherwise build it
// the other way.
//
// Wire forms: manage_script takes command, name and source as JSON strings;
// fetch takes reference as a string. No parameter admits a second form.

const (
	publishes2939 = `def main():
    """Publishes the site's prices."""
    platform.call("manage_site", {"command": "publish", "site": "acc-2939", "files": []})
`
	releases2939 = `def main():
    """Publishes the site's prices."""
    platform.call("manage_site", {"command": "promote", "site": "acc-2939", "from": "dev", "to": "prod"})
`
	updates2939 = `def main():
    """Refreshes the site's prices."""
    platform.call("manage_resource", {"action": "replace_content", "reference": "mcp:resource:x", "content": "{}"})
`
)

func TestIssue2939_AnAgentIsToldWhereChangingDataBelongs(t *testing.T) {
	c := connect(t)
	for slug, wants := range map[string][]string{
		"platform-pages-and-sites":          {"Content folders", "platform-building-a-website"},
		"platform-building-a-website":       {"content never releases", "replace_content"},
		"platform-applications":             {"never releases"},
		"platform-application-environments": {"never releases"},
	} {
		page := asJSON(fetch2917(t, c, "mcp:knowledge_page:"+slug))
		for _, want := range wants {
			if !strings.Contains(strings.ToLower(page), strings.ToLower(want)) {
				t.Errorf("%s does not say %q", slug, want)
			}
		}
	}
	for _, tool := range c.tools() {
		if tool.Name == "manage_site" || tool.Name == "manage_application" {
			if !strings.Contains(strings.ToLower(tool.Description), "never releases") {
				t.Errorf("%s does not state the rule", tool.Name)
			}
		}
	}
	if help := asJSON(c.call("manage_script", map[string]any{"command": "help"})); !strings.Contains(strings.ToLower(help), "never releases") {
		t.Errorf("manage_script help does not state the rule")
	}
}

// A script that publishes is warned about and not refused, one that promotes
// is refused when it runs (and at save, #2961); one that updates a
// file is not warned about.
func TestIssue2939_AScriptThatReleasesIsWarnedAbout(t *testing.T) {
	c := connect(t)
	said := asJSON(c.call("manage_script", map[string]any{"command": "validate", "name": "acc-2939", "source": publishes2939}))
	if !strings.Contains(said, "automation-releases") || !strings.Contains(said, "replace_content") {
		t.Errorf("validate of a script that publishes: %s", said)
	}
	if clean := asJSON(c.call("manage_script", map[string]any{"command": "validate", "name": "acc-2939", "source": updates2939})); strings.Contains(clean, "automation-releases") {
		t.Errorf("validate of a script that updates a file: %s", clean)
	}
	ran := asJSON(c.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-2939", "source": releases2939, "allow_writes": true}))
	if !strings.Contains(ran, "an automation never releases") || !strings.Contains(ran, "replace_content") {
		t.Errorf("a script's promote: %s", ran)
	}
}
