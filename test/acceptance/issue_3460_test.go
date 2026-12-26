//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3460: the reference of the portal's own API.
//
// Wire forms: query strings only.

const referenceAPI = "/api/v1/portal/api-reference"

// TestIssue3460_APastedAddressFindsItsOperation, and its page names what a call
// needs.
func TestIssue3460_APastedAddressFindsItsOperation(t *testing.T) {
	peer := connectAs(t, devPeerAPIKey)
	list := rows(t, peer.got(referenceAPI+"/list?q=/api/v1/portal/prompts/list"), "operations")
	if len(list) == 0 || list[0]["path"] != "/portal/prompts/list" || list[0]["for"] != "everyone" {
		t.Fatalf("a pasted address finds %v", list)
	}
	made := peer.got(referenceAPI + "/operations/post.portal.prompts.create")
	if made["method"] != http.MethodPost || made["reads"] != false || made["body"] == nil || made["shapes"] == nil {
		t.Errorf("the page of an operation: %v", made)
	}
	says(t, peer.does(http.StatusNotFound, http.MethodGet, referenceAPI+"/operations/get.nothing", "", nil), "not in this version")
}

// TestIssue3460_AdministratorsRoutesAreMarked: no operation of the admin API is
// listed as one for everyone.
func TestIssue3460_AdministratorsRoutesAreMarked(t *testing.T) {
	out := connectAs(t, devPeerAPIKey).got(referenceAPI + "/list?f.for=everyone&per_page=200&q=/admin/")
	for _, op := range rows(t, out, "operations") {
		if path := asString(op["path"]); len(path) > 7 && path[:7] == "/admin/" {
			t.Errorf("%s %s is listed for everyone", op["method"], path)
		}
	}
}
