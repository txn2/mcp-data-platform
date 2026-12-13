//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3036: a replica listed a connection that another replica had deleted.
// `list_connections` reported every connection the answering process served
// before it read the store, so a connection deleted through one replica was
// still named by another until the reload bus told it of the delete. Whether a
// listing on the other replica named it depended on which arrived first.
//
// What these hold, with two replicas over one database reached one at a time:
// the moment a delete returns on one replica, the other's very next
// `list_connections` does not name the connection, every time, not just when
// the bus wins; and the connections a replica serves with no row by design
// (the platform's own `platform-admin` and `util`) are still listed.
//
// Wire forms: `list_connections`'s `purpose` is typed `string` in the tool
// schema and admits one JSON form, sent as literal tools/call params. The
// admin REST routes are called as #1757's are: a JSON body on the save, no
// body on the delete.

// issue3036Rounds is how many times the delete is raced against the other
// replica's listing. One round could pass because the bus arrived first.
const issue3036Rounds = 8

// TestIssue3036_ADeletedConnectionIsGoneFromTheOtherReplicaAtOnce deletes on
// one replica and lists on the other with nothing between, round after round.
func TestIssue3036_ADeletedConnectionIsGoneFromTheOtherReplicaAtOnce(t *testing.T) {
	a, b := connectReplicaPair(t)
	catalogID := issue1757Catalog(t, a)
	for round := range issue3036Rounds {
		name := issue1757Register(t, a, "deleted", catalogID)
		// b lists it first, so b serves it, which is the state the defect needs.
		if _, found := issue1757Find(issue1757List(t, b), name); !found {
			t.Fatalf("round %d: %s does not name %s before the delete, so the delete proves nothing", round, b.base, name)
		}
		if status, _ := a.rest(http.MethodDelete, "/api/v1/admin/connection-instances/api/"+name, http.NoBody); status != http.StatusNoContent && status != http.StatusOK {
			t.Fatalf("round %d: deleting %s on %s: HTTP %d", round, name, a.base, status)
		}
		if _, found := issue1757Find(issue1757List(t, b), name); found {
			t.Fatalf("round %d: %s still names %s the moment %s deleted it", round, b.base, name, a.base)
		}
	}
}

// TestIssue3036_AConnectionServedWithNoRowIsStillListed: the platform
// registers its own connections without a row, and the rule that drops a
// deleted connection must not drop them.
func TestIssue3036_AConnectionServedWithNoRowIsStillListed(t *testing.T) {
	a, b := connectReplicaPair(t)
	for _, c := range []*client{a, b} {
		rows := issue1757List(t, c)
		for _, name := range []string{"platform-admin", "util"} {
			if _, found := issue1757Find(rows, name); !found {
				t.Errorf("%s does not list the platform's own %s connection", c.base, name)
			}
		}
	}
}
