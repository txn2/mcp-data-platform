//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3436: the Dashboard says how the requests to connected services go,
// or that this platform has no metrics server to know it from.
//
// Wire forms: the routes take strings in the address. No parameter admits a
// second form.

func TestIssue3436_TheRequestsOrThatTheyAreNotMeasured(t *testing.T) {
	c := connect(t)
	const page = "/api/v1/admin/dashboard/api"
	out := c.got(page + "?at=24h&tz=UTC")
	switch out["metrics"] {
	case "off":
		if out["now"] != nil {
			t.Errorf("numbers without a source: %v", out)
		}
	case "on":
		if out["now"] == nil || out["steps"] == nil {
			t.Errorf("no numbers: %v", out)
		}
		if status, _ := c.rest(http.MethodGet, page+"?connection=no-such-connection", http.NoBody); status != http.StatusNotFound {
			t.Errorf("a connection that does not exist: %d", status)
		}
	default:
		t.Errorf("metrics is %v", out["metrics"])
	}
	if status, _ := c.rest(http.MethodGet, page+"?endpoint=GET+/v1/orders", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("an endpoint of no connection: %d", status)
	}
	onlyAdministrators(t, page)
}
