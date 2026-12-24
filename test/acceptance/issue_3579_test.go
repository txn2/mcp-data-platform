//go:build integration

package acceptance

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Issue #3579: the new frame around every portal page and the parts most pages
// use. Each criterion is a person doing one thing in a browser on a running
// platform (ui/e2e/portal-parts), with what it did read back through the tool
// or route a client uses.
//
// Wire forms: save_asset, manage_asset and manage_project take strings here,
// and the portal's routes are called as the portal calls them. No parameter
// touched admits a second form.

const words3579 = "For the meeting on Monday"

// asset3579 saves a Markdown document as c and returns its id and name.
func asset3579(t *testing.T, c *client, label string) (id, name string) {
	t.Helper()
	name = fmt.Sprintf("acc3579%s%d", label, time.Now().UnixNano())
	saved := c.call("save_asset", map[string]any{
		"name": name, "content_type": "text/markdown", "content": "First words\n", "description": "Acceptance #3579.",
	})
	id, _ = saved["asset_id"].(string)
	if id == "" {
		t.Fatalf("saving the asset: %v", saved)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	return id, name
}

// parts3579 runs one browser case as the person key belongs to.
func parts3579(t *testing.T, grep, key string, extra ...string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("finding the repository: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "npx", "playwright", "test", "--config", "e2e/portal-parts/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "PARTS_BASE_URL="+baseURL(), "PARTS_API_KEY="+key), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// content3579 is what the asset's page reads as its content now.
func content3579(t *testing.T, c *client, id string) string {
	t.Helper()
	status, _, body := c.restGet("/api/v1/portal/assets/"+id+"/content", nil)
	if status != http.StatusOK {
		t.Fatalf("reading the content of %s: %d %s", id, status, body)
	}
	return body
}

// TestIssue3579_AKeySignsInAndARefusedOneStaysToBePutRight: a wrong key is
// marked and kept, and the right one opens Home.
func TestIssue3579_AKeySignsInAndARefusedOneStaysToBePutRight(t *testing.T) {
	parts3579(t, "a refused key stays", devOwnerAPIKey)
}

// TestIssue3579_EverySectionOpensUnderItsOwnName: an administrator opens each
// section from All sections, and the page that opens has that name.
func TestIssue3579_EverySectionOpensUnderItsOwnName(t *testing.T) {
	parts3579(t, "every section opens", connect(t).apiKey)
}

// TestIssue3579_SearchOpensAnItemWithTheKeyboard: typing an item's name lists
// it, and Enter opens it.
func TestIssue3579_SearchOpensAnItemWithTheKeyboard(t *testing.T) {
	id, name := asset3579(t, connectAs(t, devOwnerAPIKey), "search")
	parts3579(t, "search finds an item", devOwnerAPIKey, "PARTS_ASSET="+id, "PARTS_NAME="+name)
}

// TestIssue3579_AnUnknownAddressSaysSo: an address with no page says so and
// has a way to Home.
func TestIssue3579_AnUnknownAddressSaysSo(t *testing.T) {
	parts3579(t, "an address that is not there", devOwnerAPIKey)
}

// TestIssue3579_AccessIsAskedForAndGiven: somebody who cannot open an item asks
// its owner, the owner lets them open it from the share dialog, and it opens
// for them to read and not to change.
func TestIssue3579_AccessIsAskedForAndGiven(t *testing.T) {
	owner, analyst := connectAs(t, devOwnerAPIKey), connectAs(t, devAnalystKey)
	id, name := asset3579(t, owner, "access")
	env := []string{"PARTS_ASSET=" + id, "PARTS_NAME=" + name, "PARTS_WORDS=" + words3579}
	path := "/api/v1/portal/assets/" + id

	if status, _ := analyst.rest(http.MethodGet, path, http.NoBody); status == http.StatusOK {
		t.Fatal("the analyst can open the asset before anyone let them")
	}
	parts3579(t, "somebody without access asks", devAnalystKey, env...)
	if status, _ := analyst.rest(http.MethodGet, path, http.NoBody); status == http.StatusOK {
		t.Fatal("asking alone opened the asset")
	}
	parts3579(t, "the owner lets them open it", devOwnerAPIKey, env...)
	parts3579(t, "the person who asked opens it", devAnalystKey, env...)
	if status, out := analyst.rest(http.MethodPut, path+"/content", strings.NewReader("changed")); status < http.StatusBadRequest {
		t.Errorf("a person let in to read changed the asset: %d %v", status, out)
	}
}

// TestIssue3579_AnItemIsAddedToAProject: the project then holds the item.
func TestIssue3579_AnItemIsAddedToAProject(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	id, name := asset3579(t, owner, "project")
	project := project2892(t, owner, "acc3579 project", "")
	got := owner.call("manage_project", map[string]any{"command": "get", "project": project})
	title, _ := got["name"].(string)
	if title == "" {
		t.Fatalf("the project has no name: %v", got)
	}
	parts3579(t, "an item is added to a project", devOwnerAPIKey, "PARTS_ASSET="+id, "PARTS_NAME="+name, "PARTS_PROJECT="+title)
	if after := fmt.Sprint(owner.call("manage_project", map[string]any{"command": "get", "project": project})); !strings.Contains(after, id) {
		t.Errorf("the project does not hold %s: %s", id, after)
	}
}

// TestIssue3579_AnEarlierVersionIsMadeCurrent: a document changed in the editor
// is version 2, and going back to version 1 makes a version 3 that reads as
// version 1 did, with version 2 kept.
func TestIssue3579_AnEarlierVersionIsMadeCurrent(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	id, name := asset3579(t, owner, "version")
	parts3579(t, "a document is changed in the editor", devOwnerAPIKey, "PARTS_ASSET="+id, "PARTS_NAME="+name, "PARTS_WORDS="+words3579)
	if now := content3579(t, owner, id); strings.TrimSpace(now) != "First words" {
		t.Errorf("after going back the asset reads %q", now)
	}
	status, _, second := owner.restGet("/api/v1/portal/assets/"+id+"/versions/2/content", nil)
	if status != http.StatusOK || !strings.Contains(second, words3579) {
		t.Errorf("version 2 is not kept as it was saved: %d %q", status, second)
	}
}

// TestIssue3579_DeletingAsksFirst: Cancel keeps the item, and the question's
// own button deletes it.
func TestIssue3579_DeletingAsksFirst(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	id, name := asset3579(t, owner, "delete")
	parts3579(t, "deleting asks first", devOwnerAPIKey, "PARTS_ASSET="+id, "PARTS_NAME="+name)
	if status, _ := owner.rest(http.MethodGet, "/api/v1/portal/assets/"+id, io.Reader(http.NoBody)); status == http.StatusOK {
		t.Error("the asset is still there after it was deleted")
	}
}

// TestIssue3579_APhoneHasTheBarAndSearch: on a phone the sections are in a bar
// of targets a finger can hit, an item's page is no wider than the screen, and
// search opens the item.
func TestIssue3579_APhoneHasTheBarAndSearch(t *testing.T) {
	id, name := asset3579(t, connectAs(t, devOwnerAPIKey), "phone")
	parts3579(t, "a phone has the bar below", devOwnerAPIKey, "PARTS_ASSET="+id, "PARTS_NAME="+name)
}
