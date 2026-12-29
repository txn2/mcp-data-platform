//go:build integration

package acceptance

import (
	"fmt"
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
// Wire forms: save_asset takes name, content and content_type as strings; the
// browser sends the search in the lists' own query strings.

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

func TestIssue3696_TwoWordsStayAsTypedInEveryList(t *testing.T) {
	connect(t)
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
