//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// Acceptance for #3696: a space can be typed in the search box of a list page.
// What a person types stays as typed in every list, a space after a word asks
// the server nothing, the list shows what both words match, and a reload keeps
// the search. The cases type key by key in a browser: ui/e2e/list-search.
//
// Wire forms: every argument sent is a string; the browser sends the search in
// the lists' own query strings.

func browser3696(t *testing.T, grep string, extra ...string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/list-search/playwright.config.ts", "--grep", regexp.QuoteMeta(grep)+"$")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "LISTS_BASE_URL="+baseURL(), "LISTS_API_KEY="+devAPIKey()), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// oneInEachList3696 puts something in every list the browser types into: a list
// of nothing has no search box, and what other criteria left behind is not
// there when this one runs alone or first.
func oneInEachList3696(t *testing.T, c *client) {
	t.Helper()
	name := "acc3696-" + unique1579()
	out := c.call("save_asset", map[string]any{"name": name, "content": "# One", "content_type": "text/markdown"})
	remove := func(tool string, args map[string]any) {
		t.Cleanup(func() { _, _, _ = c.callRaw(tool, args) })
	}
	remove("manage_asset", map[string]any{"action": "delete", "asset_id": out["asset_id"]})
	collection1832(t, c, name, nil)
	createResource1554(t, c, name, "")
	c.call("manage_prompt", map[string]any{"command": "create", "name": name, "content": "One", "description": "Acceptance #3696"})
	remove("manage_prompt", map[string]any{"command": "delete", "name": name})
	c.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #3696.", "source": "def main():\n    \"\"\"Does nothing.\"\"\"\n    platform.result(1)\n"}, nil)
	remove("manage_script", map[string]any{"command": "delete", "name": name})
	c.call("manage_site", map[string]any{"command": "create", "name": name, "description": "Acceptance #3696"})
	remove("manage_site", map[string]any{"command": "delete", "site": name})
	email := name + "@example.com"
	if status, body := c.rest(http.MethodPost, "/api/v1/admin/users", jsonBody(t, map[string]any{"email": email})); status != http.StatusCreated {
		t.Fatalf("adding a user: %d %v", status, body)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/admin/users/"+email, nil) })
}

func TestIssue3696_TwoWordsStayAsTypedInEveryList(t *testing.T) {
	oneInEachList3696(t, connect(t))
	browser3696(t, "two words stay as typed in every list")
}

func TestIssue3696_ASpaceAsksNothingAndTheListMatches(t *testing.T) {
	c := connect(t)
	words := fmt.Sprintf("quarterly forecast%d", time.Now().UnixNano())
	out := c.call("save_asset", map[string]any{"name": words, "content": "# Forecast", "content_type": "text/markdown"})
	id, _ := out["asset_id"].(string)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	browser3696(t, "a space sends nothing, the list matches, and a reload keeps the words", "LISTS_WORDS="+words)
}
