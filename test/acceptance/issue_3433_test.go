//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Issue #3433: Personal settings: which emails, and the keys of a person.
//
// Wire forms: categories is an object of strings, expires_in a string. No
// parameter admits a second form.

// TestIssue3433_AnEmailChoiceIsKeptAndPutBack, and says when the daily one goes
// out.
func TestIssue3433_AnEmailChoiceIsKeptAndPutBack(t *testing.T) {
	peer := connectAs(t, devPeerAPIKey)
	const prefs = "/api/v1/portal/notification-prefs"
	before := peer.got(prefs)
	was := asString(under(before, "categories", "share"))
	next := "daily"
	if was == next {
		next = "off"
	}
	t.Cleanup(func() {
		peer.based(http.MethodPut, prefs, "", map[string]any{"categories": map[string]any{"share": was}})
	})
	saved := peer.does(http.StatusOK, http.MethodPut, prefs, "", map[string]any{"categories": map[string]any{"share": next}})
	if under(saved, "categories", "share") != next || len(asMap(saved["categories"])) != len(asMap(before["categories"])) {
		t.Errorf("after the change: %v", saved)
	}
	at, err := time.Parse(time.RFC3339, asString(saved["daily_at"]))
	if wait := time.Until(at); err != nil || wait < -time.Minute || wait > 25*time.Hour {
		t.Errorf("the next daily email is at %v", saved["daily_at"])
	}
}

// TestIssue3433_AKeySaysWhenItWasUsed and never its value again.
func TestIssue3433_AKeySaysWhenItWasUsed(t *testing.T) {
	session := issue1759Session(t, issue1759AnalystEmail, issue1759AnalystPass)
	token := issue1759SignIn(t, issue1759AnalystEmail, issue1759AnalystPass)
	name := issue1759Name("3433")
	value := issue1759CreateOwn(t, session, name)
	t.Cleanup(func() { issue1759DeleteOwn(t, token, name) })
	mine := func() map[string]any {
		t.Helper()
		_, out := session.do(t, http.MethodGet, issue1759PortalKeysPath, nil)
		noCanary(t, "the list of keys", []byte(asJSON(out)), map[string]string{"key": value})
		return named(rows(t, out, "keys"), "name", name)
	}
	if key := mine(); key == nil || key["set_in"] != "portal" || key["made_by_admin"] != false || key["last_used_at"] != nil || key["made_at"] == nil {
		t.Fatalf("the new key: %v", key)
	}
	issue1759Me(t, value)
	waitFor(t, "the use of the key", func() (bool, string) {
		key := mine()
		return key["last_used_at"] != nil, asJSON(key)
	})
}
