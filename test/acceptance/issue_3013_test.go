//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Acceptance for #3013: a catalog spec saved with base_path "/" resolves its
// operations to their own paths, never "//", and the spec route takes a
// change to base_path, title or description alone, keeping what is stored.
//
// Wire forms: api_invoke_endpoint takes connection and operation_id as JSON
// strings. The admin spec route takes a JSON object: source_kind, content
// and base_path as JSON strings for the first save; base_path alone, title
// alone, and base_path as the empty string to clear it, for the later ones.

// spec3013 declares one operation and no servers, so the catalog's
// base_path alone places it on the upstream.
const spec3013 = `{
  "openapi": "3.0.3", "info": {"title": "Orders", "version": "1"},
  "paths": {"/orders": {"get": {"operationId": "listOrders", "responses": {"200": {"description": "ok"}}}}}
}`

// upstream3013 answers every request and records the path it was sent to.
type upstream3013 struct {
	mu    sync.Mutex
	paths []string
}

func (u *upstream3013) serve(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	u.paths = append(u.paths, r.URL.Path)
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"path": %q}`, r.URL.Path)
}

func (u *upstream3013) reached(path string) bool {
	return slices.Contains(u.sent(), path)
}

// sent is every path the upstream was sent, in order.
func (u *upstream3013) sent() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.paths)
}

// setup3013 makes a catalog holding spec3013 saved with base path base, and
// an api connection over a recording upstream, and returns the catalog's
// spec route, the connection and the upstream.
func setup3013(t *testing.T, c *client, base string) (specRoute, conn string, up *upstream3013) {
	t.Helper()
	up = &upstream3013{}
	srv := httptest.NewServer(http.HandlerFunc(up.serve))
	t.Cleanup(srv.Close)

	conn = fmt.Sprintf("acc-3013-%d", time.Now().UnixNano())
	catalogs := "/api/v1/admin/api-catalogs"
	specRoute = catalogs + "/" + conn + "/specs/orders"
	connRoute := "/api/v1/admin/connection-instances/api/" + conn
	t.Cleanup(func() {
		c.rest(http.MethodDelete, connRoute, http.NoBody)
		c.rest(http.MethodDelete, catalogs+"/"+conn, http.NoBody)
	})
	cfg := fixtureConnectionConfig(conn, conn)
	cfg["base_url"] = srv.URL
	for _, step := range []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodPost, catalogs, map[string]any{"id": conn, "name": conn, "display_name": "Acceptance 3013"}},
		{http.MethodPut, specRoute, map[string]any{"source_kind": "inline", "content": spec3013, "base_path": base}},
		{http.MethodPut, connRoute, map[string]any{"config": cfg, "description": "Acceptance #3013"}},
	} {
		if status := c.restJSON(step.method, step.path, step.body); !succeeded(status) {
			t.Fatalf("%s %s: HTTP %d", step.method, step.path, status)
		}
	}
	return specRoute, conn, up
}

// invoke3013 calls listOrders by its operation id and returns the path the
// call resolved to.
func invoke3013(t *testing.T, c *client, conn string) string {
	t.Helper()
	out := c.call("api_invoke_endpoint", map[string]any{
		"connection": conn, "operation_id": "listOrders",
		"purpose": "Acceptance #3013: an operation of a spec saved with a root base path.",
	})
	if status, _ := out["status"].(float64); status != http.StatusOK {
		t.Fatalf("listOrders answered %v: %v", out["status"], out)
	}
	path, _ := out["resolved_path"].(string)
	return path
}

// reload3013 bounds the wait for a spec change to reach every replica. The one
// that saved it serves it at once; the others when the reload announcement
// arrives (#3230, docs/server/api-gateway.md), and a call can land on any.
const reload3013 = 10 * time.Second

// awaitPath3013 calls listOrders until the upstream is sent want.
func awaitPath3013(t *testing.T, c *client, conn string, up *upstream3013, want string) {
	t.Helper()
	before := len(up.sent())
	for deadline := time.Now().Add(reload3013); ; time.Sleep(100 * time.Millisecond) {
		invoke3013(t, c, conn)
		after := up.sent()
		if len(after) > before && after[len(after)-1] == want {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("%s after the change the upstream is still sent %v; want %s", reload3013, after[before:], want)
			return
		}
	}
}

func TestIssue3013_ARootBasePathResolvesOperationsToTheirOwnPaths(t *testing.T) {
	c := connect(t)
	_, conn, up := setup3013(t, c, "/")
	path := invoke3013(t, c, conn)
	if strings.Contains(path, "//") || !strings.HasSuffix(path, "/orders") {
		t.Errorf("listOrders resolved to %q; want /orders", path)
	}
	if !up.reached("/orders") {
		t.Errorf("the upstream was not sent /orders: %v", up.sent())
	}
}

func TestIssue3013_TheBasePathChangesAlone(t *testing.T) {
	c := connect(t)
	specRoute, conn, up := setup3013(t, c, "/")

	status, body := c.rest(http.MethodPut, specRoute, jsonBody(t, map[string]any{"base_path": "/v2"}))
	if !succeeded(status) {
		t.Fatalf("PUT base_path alone: HTTP %d %v", status, body)
	}
	awaitPath3013(t, c, conn, up, "/v2/orders")

	// A title alone keeps the base path and the operation.
	if status := c.restJSON(http.MethodPut, specRoute, map[string]any{"title": "Orders API"}); !succeeded(status) {
		t.Fatalf("PUT title alone: HTTP %d", status)
	}
	_, got := c.rest(http.MethodGet, specRoute, http.NoBody)
	if got["title"] != "Orders API" || got["base_path"] != "/v2" || got["operation_count"] != float64(1) {
		t.Errorf("after a title change the spec reads %v; want title Orders API, base_path /v2 and its one operation", got)
	}

	// The empty string clears it, and the operation sits at its own path.
	if status := c.restJSON(http.MethodPut, specRoute, map[string]any{"base_path": ""}); !succeeded(status) {
		t.Fatalf("PUT base_path cleared: HTTP %d", status)
	}
	awaitPath3013(t, c, conn, up, "/orders")
}

// A change to the metadata of a spec the catalog does not hold is refused,
// and says what a new spec needs.
func TestIssue3013_MetadataForAnUnknownSpecIsRefused(t *testing.T) {
	c := connect(t)
	specRoute, _, _ := setup3013(t, c, "/")
	missing := strings.TrimSuffix(specRoute, "orders") + "absent"
	status, body := c.rest(http.MethodPut, missing, jsonBody(t, map[string]any{"base_path": "/v2"}))
	if status != http.StatusNotFound || !strings.Contains(asJSON(body), "source_kind") {
		t.Errorf("metadata for an absent spec: HTTP %d %v; want 404 naming source_kind", status, body)
	}
}
