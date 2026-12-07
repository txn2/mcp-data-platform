//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2922: set_identity_provider answers with the time it stored.
//
// Wire forms: manage_application set_identity_provider and identity_providers
// take command, application, environment, issuer, client_id and client_secret
// as strings and scopes as a list of strings. No parameter touched admits a
// second form.

func TestIssue2922_SettingAProviderAnswersWithTheStoredTime(t *testing.T) {
	a := newApp2878(t, "acc2922-", []string{"dev", "prod"}, []string{"dev"})
	set := asJSON(a.setProvider(t, "dev"))
	if strings.Contains(set, "0001-01-01") || !strings.Contains(set, `"updated_at"`) {
		t.Fatalf("the answer carries no stored time: %s", set)
	}
	at := set[strings.Index(set, `"updated_at":"`):]
	at = at[:strings.Index(at[14:], `"`)+15]
	listed := a.admin.callText2878("manage_application", map[string]any{"command": "identity_providers", "application": a.name})
	if !strings.Contains(strings.ReplaceAll(listed, `": "`, `":"`), at) {
		t.Errorf("identity_providers does not show %s: %s", at, listed)
	}
	id, value := clientOf2878("prod")
	ok, text := a.admin.callRaw2539("manage_application", map[string]any{
		"command": "set_identity_provider", "application": a.name, "environment": "prod", "issuer": issuer2878(),
		"client_id": id, "client_secret": secret2878(t, a.admin, value), "scopes": []string{"openid", "email"}, "reason": "acceptance 2922",
	})
	if ok || !strings.Contains(text, "APPROVAL_REQUIRED") || strings.Contains(text, "0001-01-01") {
		t.Errorf("a change waiting for approval: %s", text)
	}
}
