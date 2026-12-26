//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3372: the sign-in page of an environment says what to enter at the
// sign-in service, checks an address before it is saved, and lists who is signed in.
//
// Wire forms: GET .../environments/{env}/sign-in takes no parameter; POST
// .../sign-in/check-address takes issuer as a JSON string, and .../sign-in/test client_id and client_secret too; GET .../sessions/list takes q,
// f.<name> and sort.

func TestIssue3372_AnAddressIsCheckedBeforeItIsSaved(t *testing.T) {
	c, admin := connect(t), connect(t)
	base := "/api/v1/portal/applications/" + app2539(t, c, admin, "signin3372")
	env := base + "/environments/prod"
	out := admin.got(env + "/sign-in")
	if out["callbacks"] == nil || out["secrets"] == nil || asString(out["version"]) == "" || number2588(out["signed_in"]) != 0 {
		t.Fatalf("the sign-in page: %v", out)
	}
	before := asJSON(admin.got(base + "/identity"))
	status, checked := admin.rest(http.MethodPost, env+"/sign-in/check-address", jsonBody(t, map[string]any{"issuer": "https://no-such-service.example.invalid"}))
	if status != http.StatusOK || checked["outcome"] != "no_answer" || asString(checked["detail"]) == "" {
		t.Errorf("an address nothing answers at: %d %v", status, checked)
	}
	if after := asJSON(admin.got(base + "/identity")); after != before {
		t.Errorf("the check stored something: %s, before %s", after, before)
	}
	if status, _ := connectAs(t, devAnalystKey).rest(http.MethodPost, env+"/sign-in/check-address", jsonBody(t, map[string]any{"issuer": "https://login.example.com"})); status/100 != 4 {
		t.Errorf("an analyst checked an address: %d", status)
	}
	// A stored secret goes to no service that is not saved here (#3584).
	status, tried := admin.rest(http.MethodPost, env+"/sign-in/test", jsonBody(t, map[string]any{
		"issuer": "https://no-such-service.example.invalid", "client_id": "shop", "client_secret": "not-there",
	}))
	if status != http.StatusOK || tried["outcome"] != "not_saved" || !strings.Contains(asString(tried["detail"]), "Save the settings first") {
		t.Errorf("a stored secret for a service that is not saved: %d %v", status, tried)
	}
	people := admin.got(env + "/sessions/list?q=kim&f.active=24h&sort=name")
	if number2588(people["total"]) != 0 || strings.Contains(asJSON(people), "public_id") {
		t.Errorf("who is signed in: %v", people)
	}
}
