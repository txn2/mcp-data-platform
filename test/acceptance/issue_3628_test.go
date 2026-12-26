//go:build integration

package acceptance

import (
	"fmt"
	"net/url"
	"testing"
	"time"
)

// Acceptance for #3628: the files that "Add to this project" finds are answered without
// being counted, the ones with the words in their name before the ones whose folder has
// them. That each kind is shown as it answers, and a slow or failed one is named, is held
// by ui/src/pages/projects/overview/toAdd.test.ts.
//
// Wire forms: GET /api/v1/portal/resources/list takes only, per_page and q as query strings.

func TestIssue3628_AFileIsFoundByItsNameBeforeItsFolder(t *testing.T) {
	c := connect(t)
	word := fmt.Sprintf("found3628x%d", time.Now().UnixNano())
	byName := file3613(t, c, "speed-3628", "Plan "+word)
	byFolder := file3613(t, c, word, "Newer plan")
	found := c.got("/api/v1/portal/resources/list?" + url.Values{"only": {"rows"}, "per_page": {"8"}, "q": {word}}.Encode())
	items := asList(found["items"])
	if len(items) != 2 || items[0]["id"] != byName || items[1]["id"] != byFolder {
		t.Errorf("the files are %s, not %s by its name and then %s by its folder", asJSON(found["items"]), byName, byFolder)
	}
	if found["capped"] == true || found["total"] != float64(2) {
		t.Errorf("there are %v, capped %v", found["total"], found["capped"])
	}
}
