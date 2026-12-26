//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Issue #3447: the Change Log names who changed what in the words of the
// pages, compares a text with the one before it, and offers an earlier text.
//
// Wire forms: the routes take strings in the address and one JSON object. No
// parameter admits a second form.

const (
	changes3447 = "/api/v1/admin/config/changes/list"
	text3447    = "/api/v1/admin/config/entries/tool.search.description"
)

// TestIssue3447_AnEarlierTextIsFoundComparedAndUsedAgain: an administrator
// finds the change of a tool's description by a word of it, reads both texts,
// uses the earlier one again, and is refused when somebody saved since.
func TestIssue3447_AnEarlierTextIsFoundComparedAndUsedAgain(t *testing.T) {
	c := connect(t)
	word := fmt.Sprintf("acc3447w%d", time.Now().UnixNano())
	first, second := "Find data. "+word+" one", "Find data. "+word+" one two three"
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, text3447, http.NoBody) })
	for _, text := range []string{first, second} {
		if status, out := c.based(http.MethodPut, text3447, "", map[string]any{"value": text}); status != http.StatusOK {
			t.Fatalf("saving the description: %d %v", status, out)
		}
	}
	list := c.got(changes3447 + "?f.kind=tool_description&f.at=1h&q=" + word)
	items := rows(t, list, "items")
	if len(items) != 2 || list["recorded"] != true {
		t.Fatalf("want the two changes, have %v", list)
	}
	if items[0]["summary"] != "2 words more" || items[0]["newest"] != true || items[0]["page"] != "/admin/tools?selected=search" {
		t.Errorf("the newest change reads %v", items[0])
	}
	if name := fmt.Sprint(items[0]["name"]); !strings.HasPrefix(name, "Description of ") || strings.Contains(name, "tool.") {
		t.Errorf("the thing is called %q", name)
	}

	one := c.got(fmt.Sprintf("/api/v1/admin/config/changes/%.0f?q=%s", items[0]["id"], word))
	texts, _ := one["text"].(map[string]any)
	if texts["before"] != first || texts["after"] != second {
		t.Errorf("the two texts are %v", texts)
	}
	use, _ := one["use"].(map[string]any)
	if use["value"] != first {
		t.Fatalf("the earlier text is not offered: %v", use)
	}
	version, _ := use["version"].(string)
	if status, out := c.based(http.MethodPut, text3447, version, map[string]any{"value": first}); status != http.StatusOK {
		t.Fatalf("using the earlier text: %d %v", status, out)
	}
	if status, out := c.based(http.MethodPut, text3447, version, map[string]any{"value": second}); status != http.StatusConflict || out["changed_by"] == "" {
		t.Errorf("a save over somebody's newer text: %d %v", status, out)
	}
	if status, _ := c.based(http.MethodDelete, text3447, version, nil); status != http.StatusConflict {
		t.Errorf("going back to the original over somebody's newer text: %d", status)
	}
}

// TestIssue3447_AChangedSettingIsNamedAndNeverShown: a changed connection is
// in the log with its fields, and the secret in it is nowhere.
func TestIssue3447_AChangedSettingIsNamedAndNeverShown(t *testing.T) {
	c := connect(t)
	name := fmt.Sprintf("acc3447-%d", time.Now().UnixNano())
	secret := "never-shown-" + name
	path := "/api/v1/admin/connection-instances/s3/" + name
	body := map[string]any{"description": "Acceptance #3447", "config": map[string]any{
		"region": "us-east-1", "access_key_id": "acc3447", "secret_access_key": secret,
	}}
	if status, out := c.based(http.MethodPut, path, "", body); status >= http.StatusBadRequest {
		t.Fatalf("creating the connection: %d %v", status, out)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, path, http.NoBody) })
	status, _, text := c.restGet(changes3447+"?f.what="+url.QueryEscape("connection/s3/"+name), nil)
	if status != http.StatusOK || !strings.Contains(text, `"action":"created"`) || !strings.Contains(text, "Region") {
		t.Fatalf("the new connection in the log: %d %s", status, text)
	}
	if strings.Contains(text, secret) {
		t.Error("the log shows the secret")
	}
	if n := c.got(changes3447 + "?q=" + secret)["total"]; n != float64(0) {
		t.Errorf("a search for the secret finds %v", n)
	}
}

func TestIssue3447_OnlyAdministratorsReadIt(t *testing.T) {
	onlyAdministrators(t, changes3447, "/api/v1/admin/config/changes/1")
}
