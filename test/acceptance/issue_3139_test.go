//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3139: sharing a site with an address no one has signed in
// at is saved, never refused, and the answer says so, so a misspelt address
// is seen when it is shared; the Access list names such addresses for the
// Share dialog's "Not signed in yet". Whether an address has an account is
// answered only to someone who may change the site's sharing.
//
// Wire forms: the portal grant PUT takes email, level and environments in its
// JSON object; manage_site grant takes command, site, email and level as
// strings, sent as literal tools/call params. The person who has signed in is
// the dev realm's analyst, signed in through Keycloak and seen by the
// platform; API keys are not people and never count as a sign-in.

// TestIssue3139_AGrantSaysWhetherTheAddressHasSignedIn: a grant to the
// analyst, who has signed in, answers account_exists true and no note; a
// grant to an address no one has signed in at answers account_exists false
// and the note naming it, through the portal and manage_site alike; both are
// saved and listed, and the Access list names only the second in
// not_signed_in. A grant to a persona answers neither field.
func TestIssue3139_AGrantSaysWhetherTheAddressHasSignedIn(t *testing.T) {
	token := issue1759SignIn(t, issue1759AnalystEmail, issue1759AnalystPass)
	if status, me := issue1759Request(t, token, http.MethodGet, issue1759MePath, nil); status != http.StatusOK {
		t.Fatalf("the analyst's sign-in was not accepted: %d %v", status, me)
	}
	awaitSignInRecorded(t, issue1759AnalystEmail)

	s := newSite2559(t, keyEngineer2559)
	status, known := rest2559(t, keyEngineer2559, http.MethodPut, s.path("/access"), map[string]any{"email": issue1759AnalystEmail, "level": "view", "environments": []string{"prod"}})
	want2559(t, "sharing with the analyst", status, http.StatusOK, known)
	if known["account_exists"] != true || known["note"] != nil {
		t.Errorf("a grant to someone who has signed in answered %v", known["_raw"])
	}

	nobody := "acc3139-" + unique1579() + "@example.org"
	status, unknown := rest2559(t, keyEngineer2559, http.MethodPut, s.path("/access"), map[string]any{"email": nobody, "level": "view"})
	want2559(t, "sharing with an address no one has signed in at", status, http.StatusOK, unknown)
	note, _ := unknown["note"].(string)
	if unknown["account_exists"] != false || !strings.Contains(note, nobody+" has not signed in to the platform yet") || unknown["email"] != nobody {
		t.Errorf("a grant to an address no one has signed in at answered %v", unknown["_raw"])
	}

	owner := connectAs(t, keyEngineer2559)
	other := "acc3139b-" + unique1579() + "@example.org"
	got := owner.call("manage_site", map[string]any{"command": "grant", "site": s.name, "email": other, "level": "view"})
	if got["account_exists"] != false || !strings.Contains(got["note"].(string), other) { //nolint:forcetypeassert // a missing note fails the assert
		t.Errorf("manage_site grant answered %v", got)
	}

	status, list := rest2559(t, keyEngineer2559, http.MethodGet, s.path("/access"), nil)
	want2559(t, "reading the Access list", status, http.StatusOK, list)
	waiting := strs3137(list["not_signed_in"])
	if !slices.Contains(waiting, nobody) || !slices.Contains(waiting, other) || slices.Contains(waiting, issue1759AnalystEmail) {
		t.Errorf("not_signed_in is %v", waiting)
	}
	if raw, _ := list["_raw"].(string); !strings.Contains(raw, `"email":"`+nobody+`"`) {
		t.Errorf("the grant to %s was not saved: %s", nobody, raw)
	}

	status, persona := rest2559(t, keyEngineer2559, http.MethodPut, s.path("/access"), map[string]any{"persona": "analyst", "level": "view"})
	if status == http.StatusOK && (persona["account_exists"] != nil || persona["note"] != nil) {
		t.Errorf("a grant to a persona answered %v", persona["_raw"])
	}
}

// TestIssue3139_OnlySomeoneWhoMayShareLearnsWhetherAnAddressHasAnAccount:
// someone who only views the site is refused the grant and answered nothing
// of whether the address has an account, and the Access list is refused to
// them.
func TestIssue3139_OnlySomeoneWhoMayShareLearnsWhetherAnAddressHasAnAccount(t *testing.T) {
	s := newSite2559(t, keyEngineer2559)
	status, shared := rest2559(t, keyEngineer2559, http.MethodPut, s.path("/access"), map[string]any{"email": emailDirector2559, "level": "view"})
	want2559(t, "sharing the site to view", status, http.StatusOK, shared)
	status, got := rest2559(t, keyDirector2559, http.MethodPut, s.path("/access"), map[string]any{"email": issue1759AnalystEmail, "level": "view"})
	raw, _ := got["_raw"].(string)
	if status == http.StatusOK || strings.Contains(raw, "account_exists") || strings.Contains(raw, "signed in") {
		t.Errorf("a viewer's grant answered %d %s", status, raw)
	}
	_, body, _ := connectAs(t, keyDirector2559).callRaw("manage_site", map[string]any{"command": "grant", "site": s.name, "email": issue1759AnalystEmail, "level": "view"})
	if strings.Contains(body, "account_exists") || strings.Contains(body, "signed in") {
		t.Errorf("a viewer's manage_site grant answered %s", body)
	}
	if status, list := rest2559(t, keyDirector2559, http.MethodGet, s.path("/access"), nil); status == http.StatusOK {
		t.Errorf("a viewer read the Access list: %v", list["_raw"])
	}
}
