//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3424: find an operation of a service.
//
// Wire forms: query strings only.

// TestIssue3424_OperationsAreFoundByWordsAndByTopic.
func TestIssue3424_OperationsAreFoundByWordsAndByTopic(t *testing.T) {
	admin, peer := connect(t), connectAs(t, devPeerAPIKey)
	name := fixtureService(t, admin)
	if row := named(rows(t, peer.got("/api/v1/apis/list?q="+name), "items"), "name", name); row == nil || row["operations"] != float64(3) {
		t.Fatalf("the service in the list: %v", row)
	}
	path := "/api/v1/apis/" + name + "/operation-list"
	all := peer.got(path)
	if all["total"] != float64(3) || all["reads"] != float64(2) || all["changes"] != float64(1) || len(rows(t, all, "groups")) != 2 {
		t.Fatalf("the operations: %v", all)
	}
	if found := rows(t, peer.got(path+"?q=echo+body"), "items"); len(found) != 1 || found[0]["operation_id"] != "echo" {
		t.Errorf("echo body finds %v", found)
	}
	if found := peer.got(path + "?f.topic=Callers"); found["total"] != float64(2) {
		t.Errorf("the topic Callers has %v", found["total"])
	}
}

// TestIssue3424_AServiceThePersonaMayNotUseIsNotThere, in the list and by its
// address, for a persona that has another service.
func TestIssue3424_AServiceThePersonaMayNotUseIsNotThere(t *testing.T) {
	admin := connect(t)
	name, theirs := fixtureService(t, admin), fixtureService(t, admin)
	c, _ := persona2880(t, admin, "3424", theirs)
	if out := c.got("/api/v1/apis/list?q=" + theirs); out["total"] != float64(1) {
		t.Fatalf("the list lacks their own service: %v", out)
	}
	out := c.got("/api/v1/apis/list?q=" + name)
	if out["total"] != float64(0) || out["all"] != float64(1) || strings.Contains(asJSON(out), name) {
		t.Errorf("the list shows %v", out)
	}
	for _, path := range []string{"/operation-list", "/operations/echo/detail"} {
		status, there := c.rest(http.MethodGet, "/api/v1/apis/"+name+path, http.NoBody)
		_, none := c.rest(http.MethodGet, "/api/v1/apis/no-such-service"+path, http.NoBody)
		if status != http.StatusNotFound || there["detail"] != none["detail"] {
			t.Errorf("%s: %d %v, and one that is not there: %v", path, status, there, none)
		}
	}
}
