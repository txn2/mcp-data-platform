//go:build integration

package acceptance

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3084: text that names a stored secret with its placeholder
// is not refused as if it held the secret. A project field, a platform
// feedback post and an imported vendor page each holding
// {{secret:weather-api}}, {{totp:console-login}} and the documentation's
// {{secret:<name>}} are accepted through their real surfaces. The same text
// with a password beside the placeholder is refused naming the field and not
// the value; a stored secret's value written inside the braces, as written
// and in base64, is refused; braces around text that is not a valid secret
// name get no exemption.
//
// Wire forms: manage_project takes command, project and name as strings and
// fields as a JSON object of strings; manage_feedback takes action,
// trying_to, blocked_by, tool and suggestion as strings and calls as a list
// of strings; PUT /api/v1/admin/project-fields takes a JSON object of label,
// type and visibility strings; PUT /api/v1/admin/api-catalogs/{id}/knowledge
// takes a JSON object with url a string, hold a boolean and
// refresh_interval_seconds a number; the check route takes no body. Each
// parameter is sent in its one form.

// placeholders3084 is the text every surface must accept.
const placeholders3084 = "Send the header X-Key: {{secret:weather-api}}, sign in with {{totp:console-login}}, and write {{secret:<name>}} where a value goes."

// beside3084 is a credential written beside a placeholder.
const beside3084 = "{{secret:weather-api}} and password: correct-horse-battery"

// badName3084 is braces around text the secret grammar refuses.
const badName3084 = "{{secret:CorrectHorseBattery}}"

// field3084 defines a team-visible text project field and a project of the
// owner's to set it on.
func field3084(t *testing.T) (owner *client, project, fid, label string) {
	t.Helper()
	admin := connectAs(t, keyAdmin2604)
	owner = connectAs(t, keyOwner2892)
	label = "Integration notes " + unique1579()
	status, field := admin.rest(http.MethodPut, "/api/v1/admin/project-fields", jsonBody(t, map[string]any{
		"label": label, "type": "text", "visibility": "team",
	}))
	if status != http.StatusOK {
		t.Fatalf("defining a field: %d %v", status, field)
	}
	fid = asString(field["id"])
	t.Cleanup(func() { _, _ = admin.rest(http.MethodDelete, "/api/v1/admin/project-fields/"+fid, nil) })
	return owner, project2892(t, owner, "Weather feed", ""), fid, label
}

// setField3084 sets the field and returns whether it was refused, and the text.
func setField3084(t *testing.T, owner *client, project, fid, value string) (bool, string) {
	t.Helper()
	res, text, err := owner.callRaw("manage_project", map[string]any{"command": "update", "project": project, "fields": map[string]any{fid: value}})
	if err != nil {
		t.Fatalf("manage_project update: %v", err)
	}
	return res.IsError, text
}

func TestIssue3084_AProjectFieldTakesPlaceholdersAndRefusesCredentials(t *testing.T) {
	owner, project, fid, label := field3084(t)
	if refused, text := setField3084(t, owner, project, fid, placeholders3084); refused {
		t.Fatalf("a field holding only placeholders was refused: %s", text)
	}
	got := owner.call("manage_project", map[string]any{"command": "get", "project": project})
	if !strings.Contains(text2892(got["fields"]), "{{secret:weather-api}}") {
		t.Errorf("the saved field does not hold the placeholder: %v", got["fields"])
	}

	admin := connectAs(t, keyAdmin2604)
	_, value := secret2051(t, admin, nil, "acceptance-3084")
	for name, text := range map[string]string{
		"a password beside a placeholder": beside3084,
		"a stored value in the braces":    "{{secret:" + value + "}}",
		"a stored value in base64":        "{{secret:" + base64.StdEncoding.EncodeToString([]byte(value)) + "}}",
		"braces around a bad name":        badName3084,
	} {
		refused, out := setField3084(t, owner, project, fid, text)
		if !refused || !strings.Contains(out, label) {
			t.Errorf("%s: not refused naming the field: %s", name, out)
		}
		noCanary(t, name+": the refusal", []byte(out), map[string]string{"password": "correct-horse-battery", "stored value": value})
	}
}

func TestIssue3084_AFeedbackPostTakesPlaceholders(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	var ids []string
	issue2820Forget(t, &ids)
	refused, text, out := issue2820Post(t, c, fmt.Sprintf("acc-3084 placeholders %d", time.Now().UnixNano()), placeholders3084)
	if refused {
		t.Fatalf("a post holding only placeholders was refused: %s", text)
	}
	ids = append(ids, asString(out["id"]))
}

func TestIssue3084_AFeedbackPostRefusesACredentialBesideAPlaceholder(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	_, value := secret2051(t, c, nil, "acceptance-3084")
	for name, blocked := range map[string]string{
		"a password beside a placeholder": beside3084,
		"a stored value in the braces":    "{{secret:" + value + "}}",
		"a stored value in base64":        "{{secret:" + base64.StdEncoding.EncodeToString([]byte(value)) + "}}",
		"braces around a bad name":        badName3084,
	} {
		refused, text, _ := issue2820Post(t, c, fmt.Sprintf("acc-3084 %s %d", name, time.Now().UnixNano()), blocked)
		if !refused || !strings.Contains(text, "blocked_by holds") {
			t.Errorf("%s: not refused naming the field: %s", name, text)
		}
		noCanary(t, name+": the refusal", []byte(text), map[string]string{"password": "correct-horse-battery", "stored value": value})
	}
}

func TestIssue3084_AVendorPageTakesPlaceholdersAndHoldsCredentials(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	_, value := secret2051(t, admin, []string{"admin"}, "api-test-fixture")
	v := newVendor2880(t, admin, "acc-3084", nil)
	files := v.archive2880()
	files["pages/placeholders.md"] = page2880("Weather headers", "Headers.", placeholders3084)
	files["pages/beside.md"] = page2880("Beside", "Beside.", beside3084)
	files["pages/stored.md"] = page2880("Stored", "Stored.", "{{secret:"+value+"}}")
	files["pages/stored64.md"] = page2880("Stored base64", "Stored.", "{{secret:"+base64.StdEncoding.EncodeToString([]byte(value))+"}}")
	files["pages/badname.md"] = page2880("Bad name", "Bad name.", badName3084)
	v.publish(files)
	v.configure(v.url, false)
	v.setTrust(v.trusted, true)
	got := v.importNow("applied")
	pages := pageStates2880(v.view())
	if pages["placeholders"]["status"] != "serving" {
		t.Errorf("the page holding only placeholders was not imported: %v", pages["placeholders"])
	}
	if text, refused := fetchText2880(admin, v.ref("placeholders")); refused || !strings.Contains(text, "{{totp:console-login}}") {
		t.Errorf("the imported page does not read with its placeholders: %.300s", text)
	}
	for slug, want := range map[string]string{
		"beside": "a password or secret assignment", "stored": "a secret this deployment stores",
		"stored64": "a secret this deployment stores", "badname": "a password or secret assignment",
	} {
		if pages[slug]["status"] != "held" || !strings.Contains(fmt.Sprint(pages[slug]["reason"]), want) {
			t.Errorf("page %s: %v, want held naming %q", slug, pages[slug], want)
		}
	}
	noCanary(t, "the check's report and the section", []byte(asJSON(got)+asJSON(v.view())),
		map[string]string{"password": "correct-horse-battery", "stored value": value})
}
