//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #2921: an administrator marks an operation of an API
// connection as only reading, and a draft calls it without allow_writes.
//
// Wire forms: POST .../read-operations takes method and path as JSON strings,
// DELETE the same in its query; a script's api_invoke_endpoint names the
// operation by method and path and by operation_id, and a path template's
// parameters as a filled path and as path_params, each a form its schema
// admits; manage_script's allow_writes is left out.

func marks2921(conn string) string {
	return "/api/v1/admin/connection-instances/api/" + conn + "/read-operations"
}

// post2921 drafts a script making one POST, and reports whether the draft made
// it and how it was reported.
func post2921(c *client, args string) (made bool, out map[string]any) {
	c.t.Helper()
	out = c.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-2921-" + unique1579(), "source": fmt.Sprintf(`def main():
    """Searches through a POST."""
    res = platform.call("api_invoke_endpoint", {%s, "body": {"q": "x"}, "purpose": "Acceptance #2921: a search made by POST."})
    platform.result(res["status"])
`, args)})
	return out["status"] == "succeeded", out
}

func TestIssue2921_AMarkedPostRunsInADraft(t *testing.T) {
	c := connect(t)
	conn := createMultiSpecConnection(t, c) // POST /v1/echo is its operation echo
	at := `"connection": "` + conn + `", `
	byPath := at + `"method": "POST", "path": "/v1/echo"`
	forms := []string{byPath, at + `"operation_id": "echo"`}
	if made, out := post2921(c, byPath); made || !strings.Contains(asJSON(out), "allow_writes") {
		t.Fatalf("an unmarked POST in a draft: %v", out)
	}

	for who, key := range map[string]string{"an owner": devOwnerAPIKey, "an analyst": viewerKey2947} {
		p := connectAs(t, key)
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			if status, _ := p.rest(method, marks2921(conn)+"?method=POST&path=%2Fv1%2Fecho", jsonBody(t, map[string]any{"method": "POST", "path": "/v1/echo"})); status < http.StatusBadRequest {
				t.Errorf("%s reached the list with %s: %d", who, method, status)
			}
		}
	}
	status, got := c.rest(http.MethodPost, marks2921(conn), jsonBody(t, map[string]any{"method": "POST", "path": "/v1/echo"}))
	if status != http.StatusCreated || !strings.Contains(asJSON(got["operations"]), "/v1/echo") {
		t.Fatalf("marking it: %d %v", status, got)
	}
	for _, args := range forms {
		made, out := post2921(c, args)
		if !made || len(listOf(out, "writes")) != 0 {
			t.Errorf("a marked POST by %s: %v", args, out)
		}
	}
	// Nothing near it is marked with it.
	for _, args := range []string{
		at + `"method": "POST", "path": "/v1/lorem"`, at + `"method": "POST", "path": "/v1/echo/more"`, at + `"method": "PUT", "path": "/v1/echo"`,
		byPath + `, "headers": {"X-HTTP-Method-Override": "DELETE"}`, byPath + `, "query_params": {"_method": "DELETE"}`,
		at + `"method": "POST", "path": "/v1/echo/../lorem"`, at + `"method": "POST", "path": "/v1//echo"`,
		`"connection": "` + fixture2051 + `", "method": "POST", "path": "/v1/echo"`,
	} {
		if made, out := post2921(c, args); made {
			t.Errorf("an unmarked call went ahead, %s: %v", args, out)
		}
	}
	issue1904Await(t, "the mark's audit row", func() bool {
		return issue1904Count(t, devDB(t), `SELECT count(*) FROM audit_logs WHERE connection = $1 AND parameters::text LIKE '%/v1/echo%' AND user_email = 'admin@example.com' AND source = 'admin'`, conn) > 0
	})

	status, _ = c.rest(http.MethodDelete, marks2921(conn)+"?method=POST&path="+url.QueryEscape("/v1/echo"), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("taking the mark off: %d", status)
	}
	if made, out := post2921(c, byPath); made {
		t.Errorf("with the mark off the draft made it: %v", out)
	}
}

// A connection made again under a name does not inherit the marks of the one
// that was deleted: it may reach another upstream.
func TestIssue2921_ADeletedConnectionTakesItsMarks(t *testing.T) {
	c := connect(t)
	conn := createBareConnection(t, c)
	if status := c.restJSON(http.MethodPost, marks2921(conn), map[string]any{"method": "POST", "path": "/v1/echo"}); status != http.StatusCreated {
		t.Fatalf("marking: %d", status)
	}
	path := "/api/v1/admin/connection-instances/api/" + conn
	if status, _ := c.rest(http.MethodDelete, path, http.NoBody); !succeeded(status) {
		t.Fatalf("deleting the connection: %d", status)
	}
	if status := c.restJSON(http.MethodPut, path, map[string]any{"config": fixtureConnectionConfig(conn, ""), "description": "Made again"}); !succeeded(status) {
		t.Fatalf("making it again: %d", status)
	}
	if _, got := c.rest(http.MethodGet, marks2921(conn), http.NoBody); asJSON(got["operations"]) != "[]" {
		t.Errorf("the new connection has the old one's marks: %v", got)
	}
}
