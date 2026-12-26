//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3511: the Connection revocations section lists the connections that
// are signed out.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3511_TheConnectionsSignedOut(t *testing.T) {
	c := connect(t)
	view := section3502(c, "connection-revocations")
	if _, isList := view["facts"].([]any); !isList {
		t.Errorf("the section has no list of connections: %v", view)
	}
	if asString(view["also_told"]) == "" {
		t.Error("the section does not say who is told besides the recipients")
	}
}
