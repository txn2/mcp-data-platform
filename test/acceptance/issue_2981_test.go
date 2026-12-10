//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #2981: the platform's own maps page says how a hosted site is
// allowed to load the map runtime, naming the setting and where an
// administrator changes it, and the pages-and-sites page links to that
// section. Both are read the way an agent reads them, through fetch.
//
// Wire forms: fetch takes reference and purpose as strings.

const purpose2981 = "Checking how a hosted site is allowed to draw a map."

func TestIssue2981_TheMapsPageSaysHowAHostedSiteLoadsAMap(t *testing.T) {
	c := connect(t)
	maps := fmt.Sprint(c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-maps", "purpose": purpose2981}))
	for _, want := range []string{"Maps in hosted sites", "allowed origins", "Admin > Settings > Maps", "This map is not served to"} {
		if !strings.Contains(maps, want) {
			t.Errorf("the maps page does not say %q", want)
		}
	}
	sites := fmt.Sprint(c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-pages-and-sites", "purpose": purpose2981}))
	if !strings.Contains(sites, "mcp:knowledge_page:platform-maps#maps-in-hosted-sites") {
		t.Errorf("the pages-and-sites page does not link to the section")
	}
}
