//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2968: an agent's promote, rollback or release into an
// application environment only people release into waits on a person, as a
// site's does. A client that can be asked asks, naming the application, the
// environment and the release; one that cannot gets APPROVAL_REQUIRED and a
// request decided in the portal's Approvals, after which the same call goes
// ahead. The move answers decided_by, and a release keeps it.
//
// Wire forms: manage_application takes command, application and environment
// as strings and to_release as a number, sent as literal tools/call params;
// the eliciting client answers with action accept or decline and no content.
// POST /api/v1/portal/approvals/{id}/decide takes decision a string.

// prodRelease2968 is the release prod runs.
func prodRelease2968(t *testing.T, admin *client, id string) float64 {
	t.Helper()
	got := admin.call("manage_application", map[string]any{"command": "get", "application": id})
	a, _ := got["application"].(map[string]any)
	envs, _ := a["environments"].([]any)
	for _, e := range envs {
		env, _ := e.(map[string]any)
		if env["name"] == "prod" {
			n, _ := env["release"].(float64)
			return n
		}
	}
	t.Fatalf("application %s has no prod: %v", id, got)
	return 0
}

// TestIssue2968_AnAgentsPromoteWaitsInApprovals: an administrator's agent
// whose client cannot be asked gets APPROVAL_REQUIRED naming a request, prod
// does not move, an administrator approves it in the portal, and the same
// call then promotes, answering decided_by approval.
func TestIssue2968_AnAgentsPromoteWaitsInApprovals(t *testing.T) {
	admin := connectAs(t, keyAdmin2604)
	_, id := app2875(t, admin, "acc2968a-", true)
	promote := map[string]any{"command": "promote", "application": id, "environment": "dev"}

	res, text, err := admin.callRaw("manage_application", promote)
	if err != nil || !res.IsError || !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Fatalf("an agent's promote into prod was not stopped: %v %s", err, text)
	}
	for _, want := range []string{"promote release 1", "from dev to prod"} {
		if !strings.Contains(text, want) {
			t.Errorf("the answer does not name %q: %s", want, text)
		}
	}
	if got := prodRelease2968(t, admin, id); got != 0 {
		t.Errorf("prod moved to release %v before a person decided", got)
	}

	decideInPortal2643(t, requestIn2643(t, text))
	done := admin.call("manage_application", promote)
	if done["to"] != "prod" || done["decided_by"] != "approval" {
		t.Fatalf("after a person approved, the promote answered: %v", done)
	}
	if got := prodRelease2968(t, admin, id); got != 1 {
		t.Errorf("prod runs release %v after the approved promote, want 1", got)
	}
}

// TestIssue2968_TheClientAsksThePerson: a client that can be asked shows the
// application, the environment and the release; declining moves nothing, and
// accepting promotes, answering decided_by elicitation.
func TestIssue2968_TheClientAsksThePerson(t *testing.T) {
	admin := connectAs(t, keyAdmin2604)
	name, id := app2875(t, admin, "acc2968b-", true)
	ec := connectEliciting(t, keyAdmin2604, "2026-07-28")
	promote := map[string]any{"command": "promote", "application": id, "environment": "dev"}

	ec.answer("decline", nil)
	res, text, _ := ec.callRaw("manage_application", promote)
	asked := ec.prompts()
	if len(asked) == 0 {
		t.Fatalf("the client was not asked: %s", text)
	}
	q := asked[len(asked)-1]
	for _, want := range []string{"release 1", name, "dev", "prod"} {
		if !strings.Contains(q, want) {
			t.Errorf("the question does not name %q: %s", want, q)
		}
	}
	if !res.IsError {
		t.Errorf("declining did not stop the promote: %s", text)
	}
	if got := prodRelease2968(t, admin, id); got != 0 {
		t.Errorf("prod moved to release %v on a declined question", got)
	}

	ec.answer("accept", nil)
	done := ec.call("manage_application", promote)
	if done["to"] != "prod" || done["decided_by"] != "elicitation" {
		t.Fatalf("accepting: %v", done)
	}
}

// TestIssue2968_AnAgentsRollbackWaitsToo: once prod runs a release, an
// agent's rollback of prod waits on a person, and the approved rollback
// records decided_by on the release it makes.
func TestIssue2968_AnAgentsRollbackWaitsToo(t *testing.T) {
	admin := connectAs(t, keyAdmin2604)
	_, id := app2875(t, admin, "acc2968c-", false)
	admin.call("manage_application", map[string]any{"command": "promote", "application": id, "environment": "dev"})
	admin.call("manage_application", map[string]any{"command": "release", "application": id, "note": "second"})
	admin.call("manage_application", map[string]any{"command": "promote", "application": id, "environment": "dev"})
	admin.call("manage_application", map[string]any{"command": "set_environment", "application": id, "environment": "prod", "who_may_release": "people"})

	rollback := map[string]any{"command": "rollback", "application": id, "environment": "prod", "to_release": 1}
	res, text, _ := admin.callRaw("manage_application", rollback)
	if !res.IsError || !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Fatalf("an agent's rollback of prod went through: %s", text)
	}
	if got := prodRelease2968(t, admin, id); got != 2 {
		t.Errorf("prod runs release %v before a person decided, want 2", got)
	}
	decideInPortal2643(t, requestIn2643(t, text))
	done := admin.call("manage_application", rollback)
	changes, _ := done["changes"].(map[string]any)
	if changes["decided_by"] != "approval" {
		t.Errorf("the approved rollback does not record whose decision made it: %v", done)
	}
}
