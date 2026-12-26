//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Issue #3534: a form's page names who asks and what is asked, and carries the
// strict policy it always had. What was sent has a number the owner can find;
// sending the same answers again, after a lost connection, stores them once.
// A form that is not there, and a preview that is over, get a page. The rest
// of the page is run by ui/e2e/interactive/public-form.spec.ts.
//
// Wire forms: a submission is sent as JSON and form-encoded; X-Form-Send is a
// header. No other parameter admits a second form.
func TestIssue3534_AFormIsStoredOnceUnderANumber(t *testing.T) {
	admin := connect(t)
	form, table := bindForm(t, admin, "acc-3534", formFields, map[string]any{"auth_mode": "public"})

	status, header, page := page3289(t, baseURL()+"/forms/"+form+"?t=x", "")
	if status != http.StatusOK || issue2331Config(t, page)["send_header"] != "X-Form-Send" {
		t.Fatalf("the form's page: %d\n%.600s", status, page)
	}
	inPortalColors(t, "the form's page", page)
	if policy := header.Get("Content-Security-Policy"); !strings.HasPrefix(policy, "default-src 'none'") || strings.Contains(policy, "script-src 'unsafe-inline'") {
		t.Errorf("the form's policy is %q", policy)
	}

	shown := showForm(t, baseURL(), form, "t=x", nil)
	shown.waitToFill()
	send := http.Header{"X-Form-Send": {uuid.NewString()}}
	values := shown.fields(map[string]string{"email": "ann@example.com", "message": "Once"})
	first, out := submitForm(t, baseURL(), form, values, true, send)
	number := asString(out["number"])
	if first != http.StatusOK || number == "" {
		t.Fatalf("sending the form: %d %v", first, out)
	}
	if again, out := submitForm(t, baseURL(), form, values, false, send); again != http.StatusOK || out["number"] != number {
		t.Errorf("the same sending again: %d %v, want the number %s", again, out, number)
	}
	rows := formRows(t, admin, table, 1)
	if plain := strings.ToUpper(strings.ReplaceAll(rows[0].id, "-", "")); !strings.HasPrefix(plain, strings.ReplaceAll(number, "-", "")) {
		t.Errorf("the number %s is not the start of the event %s", number, rows[0].id)
	}
	if status, _ := submitForm(t, baseURL(), form, shown.fields(map[string]string{"email": "not an address"}), true, nil); status != http.StatusUnprocessableEntity {
		t.Errorf("an answer that is no address: %d, want 422", status)
	}
}

func TestIssue3534_AFormThatIsNotThereGetsAPage(t *testing.T) {
	name := endpointName("acc-3534-nobody")
	status, _, page := page3289(t, baseURL()+"/forms/"+name, "")
	oneCard(t, "no form", page)
	if status != http.StatusNotFound || !strings.Contains(page, "There is no form here") || strings.Contains(page, name) {
		t.Errorf("no form in a browser: %d\n%.600s", status, page)
	}
	if got := endpointRequest(t, baseURL(), http.MethodGet, "/forms/"+name, nil, ""); got.status != http.StatusNotFound || strings.Contains(got.body, "<html") {
		t.Errorf("no form for a program: %d %.200s", got.status, got.body)
	}
	if status, _, page := page3289(t, baseURL()+"/forms/_preview/acc-3534-over", ""); status < http.StatusBadRequest || !strings.Contains(page, "This preview has ended") {
		t.Errorf("a preview that is over: %d\n%.600s", status, page)
	}
}
