//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3313: Calls lists the person's own queries and requests,
// found by their purpose and narrowed by result and connection.
//
// Wire forms: GET .../calls/list takes q, f.*, sort, page and per_page in the
// query.

// call3313 makes one request as c and returns its row once it is listed.
func call3313(t *testing.T, c *client, word string) map[string]any {
	t.Helper()
	c.call("api_invoke_endpoint", map[string]any{
		"connection": handlerConnection, "method": "GET", "path": issue1980Path, "purpose": "Reading the " + word + " pages",
	})
	var found map[string]any
	waitFor(t, "the call in the list", func() (bool, string) {
		out := c.got("/api/v1/portal/calls/list?f.kind=api&f.at=24h&q=" + url.QueryEscape(word))
		if items := rows(t, out, "items"); len(items) == 1 {
			found = items[0]
		}
		return found != nil, fmt.Sprint(out)
	})
	return found
}

func TestIssue3313_ACallIsFoundByItsPurpose(t *testing.T) {
	admin, c, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	word := endpointName("acc3313")
	row := call3313(t, c, word)
	if row["outcome"] != "ran" || row["connection"] != handlerConnection || row["review"] != "" {
		t.Errorf("the row: %s", asJSON(row))
	}
	query := "calls/list?q=" + url.QueryEscape(word)
	if days := number2588(c.got("/api/v1/portal/" + query)["retention_days"]); days <= 0 {
		t.Errorf("the list keeps unused calls %d days", days)
	}
	for filter, want := range map[string]int{"&f.result=ran": 1, "&f.result=failed": 0, "&f.connection=" + handlerConnection: 1} {
		if got := number2588(c.got("/api/v1/portal/" + query + filter)["total"]); got != want {
			t.Errorf("%s: %d calls, want %d", filter, got, want)
		}
	}
	if got := number2588(admin.got("/api/v1/admin/" + query + "&sort=person")["total"]); got != 1 {
		t.Errorf("an administrator finds %d", got)
	}
	if got := number2588(peer.got("/api/v1/portal/" + query)["total"]); got != 0 {
		t.Errorf("another person counts %d", got)
	}
	if status, _ := peer.rest(http.MethodGet, "/api/v1/portal/calls/"+asString(row["id"])+"/page", http.NoBody); status != http.StatusNotFound {
		t.Errorf("another person opened it: %d", status)
	}
}
