//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3182: a draft that refuses a POST says an administrator can
// mark an operation that only reads, and names the one to mark. Nobody but the
// person drafting reads more than the tool and the method.
//
// Wire forms: run_draft takes name and source as strings, allow_writes left
// out, and timeout_seconds as a number; the script's api_invoke_endpoint
// addresses its operation by method and path, the method in upper and lower
// case, and by operation_id; POST .../read-operations and POST
// /api/v1/portal/scripts/{id}/dry-run take JSON objects. None admits another
// form.

// mark3182 is the sentence the refusal, the help and the API gateway page say.
const mark3182 = `An administrator can mark a POST that only reads under "Operations that only read" on its connection, and a draft then makes it as it does a GET.`

// refused3182 is the text a refused draft answers.
func refused3182(t *testing.T, out map[string]any) string {
	t.Helper()
	text := asString(out["error"])
	if out["status"] != "failed" || !strings.Contains(text, "allow_writes") {
		t.Fatalf("the draft was not refused for writing: %v", out)
	}
	return text
}

// TestIssue3182_ARefusedPostNamesTheMarkAndAMarkedOneRuns: the refusal names
// the mark, the connection, the method and the path, or the operation id when
// that is what the script gave; once marked, the same draft makes the call and
// lists no write.
func TestIssue3182_ARefusedPostNamesTheMarkAndAMarkedOneRuns(t *testing.T) {
	c := connect(t)
	conn := createMultiSpecConnection(t, c) // POST /v1/echo is its operation echo
	at := `"connection": "` + conn + `", `
	forms := map[string]string{
		at + `"method": "POST", "path": "/v1/echo"`:       `POST /v1/echo on connection "` + conn + `"`,
		at + `"method": "POST", "path": "/v1/echo?q=x31"`: `POST /v1/echo on connection "` + conn + `"`,
		at + `"operation_id": "echo"`:                     `POST operation "echo" on connection "` + conn + `"`,
	}
	for args, names := range forms {
		_, out := post2921(c, args)
		text := refused3182(t, out)
		for _, want := range []string{"api_invoke_endpoint POST persists outside this run", mark3182, "The operation to mark is " + names} {
			if !strings.Contains(text, want) {
				t.Errorf("the refusal of %s does not say %q: %s", args, want, text)
			}
		}
	}

	if status, got := c.rest(http.MethodPost, marks2921(conn), jsonBody(t, map[string]any{"method": "POST", "path": "/v1/echo"})); status != http.StatusCreated {
		t.Fatalf("marking it: %d %v", status, got)
	}
	for args := range forms {
		if made, out := post2921(c, args); !made || len(listOf(out, "writes")) != 0 {
			t.Errorf("the marked operation by %s: %v", args, out)
		}
	}
}

// TestIssue3182_OtherRefusalsReadAsTheyDid: a PUT, a DELETE, a POST that asks
// its upstream for another method, and another tool's write.
func TestIssue3182_OtherRefusalsReadAsTheyDid(t *testing.T) {
	c := connect(t)
	conn := createMultiSpecConnection(t, c)
	refusal := func(call string) string {
		return call + " persists outside this run, and a draft run does not write. Run the draft with allow_writes to let it write for real, and it will report what it wrote."
	}
	for args, want := range map[string]string{
		`"method": "PUT", "path": "/v1/echo"`:                                                   refusal("api_invoke_endpoint PUT"),
		`"method": "DELETE", "path": "/v1/echo"`:                                                refusal("api_invoke_endpoint DELETE"),
		`"method": "POST", "path": "/v1/echo", "headers": {"X-HTTP-Method-Override": "DELETE"}`: refusal("api_invoke_endpoint POST"),
	} {
		_, out := post2921(c, `"connection": "`+conn+`", `+args)
		if text := refused3182(t, out); !strings.Contains(text, want) || strings.Contains(text, "only read") {
			t.Errorf("the refusal of %s changed: %s", args, text)
		}
	}
	out := c.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-3182-" + unique1579(), "source": `def main():
    """Files a page."""
    platform.call("manage_resource", {"action": "create", "filename": "x.txt", "content": "x", "content_type": "text/plain"})
`})
	if text := refused3182(t, out); !strings.Contains(text, refusal("manage_resource action=create")) || strings.Contains(text, "only read") {
		t.Errorf("another tool's refusal changed: %s", text)
	}
}

// TestIssue3182_OnlyThePersonDraftingReadsTheOperation: a capture whose
// endpoint was refused, and the audit row of that request, name the tool and
// the method; a background draft's answer, which is kept, names the mark and
// not the path; the portal's editor names the operation to its author.
func TestIssue3182_OnlyThePersonDraftingReadsTheOperation(t *testing.T) {
	start := time.Now().UTC()
	s := newSite3070(t)
	green, failed := s.captured3070(t, "post")
	if green[0] || !strings.Contains(failed, "api_invoke_endpoint POST was refused") {
		t.Fatalf("the capture does not name the refused call: shown %v, failed %s", green, failed)
	}
	var rows string
	waitFor(t, "the refused request's audit row", func() (bool, string) {
		rows = platformText2539(t, `SELECT coalesce(string_agg(error_message, E'\n'), '') FROM audit_logs
			WHERE timestamp >= $1 AND tool_name = $2`, start, "endpoint:"+s.ep)
		return strings.Contains(rows, "api_invoke_endpoint POST persists"), rows
	})
	for where, text := range map[string]string{"the capture": failed, "the audit row": rows} {
		for _, told := range []string{s.conn, "/v1/echo", "only read", "operation to mark"} {
			if strings.Contains(text, told) {
				t.Errorf("%s repeats %q: %s", where, told, text)
			}
		}
	}

	path := "/v1/echo/" + unique1579()
	source := fmt.Sprintf(`def main():
    """Searches through a POST."""
    platform.call("api_invoke_endpoint", {"connection": %q, "method": "POST", "path": "/v1/echo/" + %q, "purpose": "Acceptance #3182: a kept refusal."})
`, s.conn, strings.TrimPrefix(path, "/v1/echo/"))
	admin := s.app.admin
	started := admin.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-3182-" + unique1579(), "source": source, "timeout_seconds": 300})
	runID := asString(started["run_id"])
	var run map[string]any
	waitFor(t, "the background draft", func() (bool, string) {
		run = admin.call("manage_script", map[string]any{"command": "get_run", "run_id": runID})
		return run["status"] == "failed", asJSON(run["status"])
	})
	kept := asString(asMap(run["draft"])["error"])
	if !strings.Contains(kept, mark3182) || strings.Contains(kept, "operation to mark") {
		t.Errorf("the background draft's refusal: %s", kept)
	}
	stored := platformText2539(t, `SELECT row_to_json(d)::text FROM script_draft_runs d WHERE id = $1`, runID)
	noCanary(t, "the kept draft", []byte(stored), map[string]string{"path the script computed": path})

	name := "acc-3182-editor-" + unique1579()
	tested := source + fmt.Sprintf(`
def test_searches():
    """The search is made."""
    testing.answer("api_invoke_endpoint", {"method": "POST"}, {"status": 200})
    main()
    assert.eq(testing.outputs().calls[0].args["path"], %q)
`, path)
	if out := admin.call("manage_script", map[string]any{"command": "create", "name": name, "source": tested}); out["status"] != "created" {
		t.Fatalf("the script was not saved: %v", out)
	}
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
	})
	id := asString(admin.call("manage_script", map[string]any{"command": "get", "name": name})["id"])
	status, dry := admin.rest(http.MethodPost, "/api/v1/portal/scripts/"+id+"/dry-run", jsonBody(t, map[string]any{}))
	if want := "The operation to mark is POST " + path; status != http.StatusOK || !strings.Contains(asString(dry["error"]), want) {
		t.Errorf("the portal's editor does not say %q: %d %v", want, status, dry)
	}
}

// TestIssue3182_TheHelpSaysTheSameSentence: manage_script command=help names
// the mark in the refusal's words.
func TestIssue3182_TheHelpSaysTheSameSentence(t *testing.T) {
	help := asString(connect(t).call("manage_script", map[string]any{"command": "help"})["dialect"])
	if !strings.Contains(strings.Join(strings.Fields(help), " "), mark3182) {
		t.Error("the help does not say how an operation that only reads is marked")
	}
}
