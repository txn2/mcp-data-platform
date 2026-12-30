//go:build integration

package acceptance

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// Acceptance for #3715: on a server with a public address, which the stack's
// replicas both have, a search result opens its item: from the search page,
// while typing, on the page that says there is nothing at an address, and in
// Knowledge; and the address "Copy link" gives opens the project. The cases
// click in a browser (ui/e2e/search-links). Every caller of inApp is given a
// full address by its own unit tests, and a server without a public address
// answers paths, which ui/src/lib/inApp.test.ts holds.
//
// Wire forms: every argument sent is a string.

// findable3715 is one item of each kind that has a page, all of one name.
func findable3715(t *testing.T) (word string) {
	t.Helper()
	c := connect(t)
	word = "acc3715x" + unique1579()
	remove := func(tool string, args map[string]any) {
		t.Cleanup(func() { _, _, _ = c.callRaw(tool, args) })
	}
	c.call("manage_site", map[string]any{"command": "create", "name": word, "description": word})
	remove("manage_site", map[string]any{"command": "delete", "site": word})
	// A site and an application share their addresses, so not one name.
	if status := c.restJSON(http.MethodPost, "/api/v1/portal/applications", map[string]any{"name": word + "-app", "description": word, "environments": []string{"dev", "prod"}}); !succeeded(status) {
		t.Fatalf("creating an application: %d", status)
	}
	remove("manage_application", map[string]any{"command": "delete", "application": word + "-app"})
	asset := c.call("save_asset", map[string]any{"name": word, "content": "# One", "content_type": "text/markdown"})
	remove("manage_asset", map[string]any{"action": "delete", "asset_id": asset["asset_id"]})
	collection1832(t, c, word, nil)
	createResource1554(t, c, word, "")
	c.call("manage_prompt", map[string]any{"command": "create", "name": word, "content": "One", "description": word})
	remove("manage_prompt", map[string]any{"command": "delete", "name": word})
	c.saveScript(map[string]any{"command": "create", "name": word, "description": word, "source": "def main():\n    \"\"\"Does nothing.\"\"\"\n    platform.result(1)\n"}, nil)
	remove("manage_script", map[string]any{"command": "delete", "name": word})
	status, page := c.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{"slug": word, "title": word, "summary": "", "body": "One.", "tags": []string{}, "force_new": true}))
	if !succeeded(status) {
		t.Fatalf("writing a page: %d %v", status, page)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+asString(page["id"]), nil) })
	project := c.call("manage_project", map[string]any{"command": "create", "name": word, "description": word})
	id := asString(asMap(project["project"])["id"])
	if id == "" {
		id = asString(project["id"])
	}
	remove("manage_project", map[string]any{"command": "delete", "project": id})
	c.call("manage_project", map[string]any{"command": "work_create", "project": id, "title": word})

	// The server answers full addresses, which is what the fault needed.
	_, got := c.rest(http.MethodGet, "/api/v1/portal/search?limit=50&q="+word, http.NoBody)
	if !strings.Contains(text2892(got), `"portal_url":"http`) {
		t.Fatalf("the search answers no full address: %s", firstRunes(text2892(got), 600))
	}
	return word
}

func TestIssue3715_AResultOfEveryKindOpensItsPage(t *testing.T) {
	word := findable3715(t)
	// The address the server gives is the one the browser is at: the stack's
	// proxy listens at another port than the public address names.
	at := os.Getenv("DEV_API_PORT")
	if at == "" {
		at = "8080"
	}
	for _, title := range []string{
		"a result of every kind opens its page",
		"what is found while typing opens its page",
		"the search of a page that is not there opens its page",
		"the search of Knowledge opens its page",
		"the copied link of a project opens it",
	} {
		t.Run(title, func(t *testing.T) {
			playwright3706(t, "search-links", title, "SEARCH_WORD="+word, "PORTAL_BASE_URL=http://localhost:"+at)
		})
	}
}
