//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3415: form submissions.
//
// Wire forms: query strings; the names of answers to show are a JSON array of strings. No
// parameter admits a second form.

// TestIssue3415_SubmissionsAreFoundAndEncryptedAnswersAskedFor, one by one, by
// the form's owner alone.
func TestIssue3415_SubmissionsAreFoundAndEncryptedAnswersAskedFor(t *testing.T) {
	admin := connect(t)
	const secret = "DE00 1234 5678"
	name, table := bindForm(t, admin, "acc-3415", `[
    {"name": "email", "type": "email", "required": True, "label": "Your address"},
    {"name": "bank", "type": "text", "label": "Bank account", "sensitive": True},
]`, map[string]any{"auth_mode": "public"})
	for _, who := range []string{"dana@example.com", "sam@example.com"} {
		shown := showForm(t, admin.base, name, "t=x", nil)
		shown.waitToFill()
		if status, out := submitForm(t, admin.base, name, shown.fields(map[string]string{"email": who, "bank": secret}), true, nil); status != http.StatusOK {
			t.Fatalf("sending the form: %d %v", status, out)
		}
	}
	formRows(t, admin, table, 2)
	id := fmt.Sprint(admin.call("manage_script", map[string]any{"command": "get", "name": name})["id"])
	path := automationsAPI + "/" + id + "/submissions/"
	if form := asJSON(admin.got(path + "form")); !strings.Contains(form, "Your address") {
		t.Errorf("the questions are not in people's words: %s", form)
	}
	list := admin.got(path + "list?q=dana")
	items := rows(t, list, "items")
	if list["total"] != float64(1) || list["all"] != float64(2) || len(items) != 1 {
		t.Fatalf("the search finds %v", list)
	}
	if text := asJSON(admin.got(path + "list")); strings.Contains(text, secret) {
		t.Error("an encrypted answer is in the list")
	}
	one := path + "one/" + fmt.Sprint(items[0]["id"])
	if page := admin.got(one); under(page, "place", "total") != float64(2) || strings.Contains(asJSON(page), secret) {
		t.Errorf("the page of one reads %v", page)
	}
	if shown := asJSON(admin.does(http.StatusOK, http.MethodPost, one+"/show", "", map[string]any{"names": []string{"bank"}})); !strings.Contains(shown, secret) {
		t.Errorf("asked for, the answer is %s", shown)
	}
	// An encrypted question is left out of the file unless it is asked for.
	if status, file := admin.restText(path + "file?format=csv"); status != http.StatusOK || strings.Contains(file, secret) || strings.Contains(file, "Bank account") || !strings.Contains(file, "Your address") {
		t.Errorf("the file reads %d %.300s", status, file)
	}
	if status, file := admin.restText(path + "file?format=csv&encrypted=include"); status != http.StatusOK || !strings.Contains(file, "Bank account") || !strings.Contains(file, secret) {
		t.Errorf("the file with the encrypted answers reads %d %.300s", status, file)
	}
	owner := connectAs(t, devOwnerAPIKey)
	for _, p := range []string{path + "form", path + "list", one} {
		if status, _ := owner.rest(http.MethodGet, p, http.NoBody); status != http.StatusNotFound && status != http.StatusForbidden {
			t.Errorf("another member reads %s: %d", p, status)
		}
	}
}
