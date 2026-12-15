//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3070's reason: a capture says why an endpoint of the page
// failed when it was refused a write, to whoever asked for the capture alone.
//
// Wire forms: manage_site capture takes site and path as strings; the
// endpoint's script names its POST by operation_id and by method and path,
// with its body an object. The page and a visitor send GET requests.

// TestIssue3070_ACaptureSaysWhichCallWasRefused: the failed entry names the
// tool and method and nothing the script said; the page, and a visitor whose
// request fails, read only that the endpoint failed.
func TestIssue3070_ACaptureSaysWhichCallWasRefused(t *testing.T) {
	const argument, errorText = "acc3070-argument", "acc3070-error-text"
	admin := connect(t)
	conn := createMultiSpecConnection(t, admin) // POST /v1/echo is its operation echo
	app := "acc3070-" + unique1579()
	admin.call("manage_application", map[string]any{"command": "create", "name": app, "description": "Acceptance #3070: a page whose endpoint writes."})
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": app})
	})
	admin.call("manage_application", map[string]any{"command": "add_environment", "application": app, "environment": "dev"})
	ep := endpointName("acc-3070")
	saveEndpointScript(t, admin, ep, `
def handle(req):
    """Sends what the query asks for."""
    how = req["query"].get("how", "")
    if how == "fail":
        fail("`+errorText+`")
    args = {"connection": "`+conn+`", "body": {"q": "`+argument+`"}, "purpose": "Acceptance #3070: a POST from a captured page."}
    args.update({"method": "POST", "path": "/v1/echo"} if how == "path" else {"operation_id": "echo" if how == "id" else "whoami"})
    if how == "":
        args.pop("body")
    platform.call("api_invoke_endpoint", args)
    return {"json": {"how": how}}
`, `{"params": {}, "query": {}, "caller": None}`)
	addScriptPart2517(t, admin, app, ep)
	bindEndpoint(t, admin, ep, "", map[string]any{"endpoint": ep, "methods": []string{"GET"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"}})
	s := newSite2604(t, keyAdmin2604, "acc3070-")
	admin.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{{"path": "index.html", "content": `<!doctype html><body><script>
(async function(){
  var ok = true;
  for (var how of ["id", "path", "fail"]) {
    var r = await fetch("/endpoints/` + ep + `/?how=" + how);
    var said = await r.text();
    ok = ok && r.status === 500 && said.includes("the endpoint failed") && !said.includes("api_invoke_endpoint") && !said.includes("refused");
  }
  document.body.style.background = ok ? "rgb(0,170,0)" : "rgb(220,0,0)";
})();</script>`}}})
	admin.call("manage_application", map[string]any{"command": "add_part", "application": app, "kind": "site", "part_id": s.name + "/dev", "release_mode": "coupled"})
	admin.call("manage_application", map[string]any{"command": "release", "application": app, "note": "the endpoint"})

	got, refusal := capture2949(t, admin, map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if p := got.at(600, 400); p.G < 150 || p.R > 40 {
		t.Errorf("the page read more than that the endpoint failed: %v", got.out)
	}
	// The page asks for id, path and fail one after another, and a failed
	// entry lists its address with the query's values blanked (#3075), so the
	// entries are read in the order the page asked.
	reasons := map[string]string{}
	failed, _ := got.out["failed"].([]any)
	for i, f := range failed {
		entry, _ := f.(map[string]any)
		reason, _ := entry["reason"].(string)
		if i < 3 {
			reasons[[]string{"id", "path", "fail"}[i]] = reason
		}
	}
	for _, how := range []string{"id", "path"} {
		if r := reasons[how]; !strings.Contains(r, "api_invoke_endpoint POST was refused") {
			t.Errorf("the POST by %s: its entry does not name the refused call: %q in %s", how, r, got.failed())
		}
	}
	if r, listed := reasons["fail"]; !listed || strings.Contains(r, "refused") {
		t.Errorf("an endpoint that failed for its own reason: %q in %s", r, got.failed())
	}
	for _, said := range []string{argument, errorText, conn} {
		if strings.Contains(asJSON(got.out), said) {
			t.Errorf("the capture repeats the script's %s: %v", said, got.out)
		}
	}

	visitor := endpointRequest(t, admin.base, http.MethodGet, "/environments/dev/endpoints/"+ep+"/?how=fail", bearer(admin.apiKey), "")
	if visitor.status != http.StatusInternalServerError || !strings.Contains(string(visitor.body), "the endpoint failed") || strings.Contains(string(visitor.body), errorText) {
		t.Errorf("a visitor's own failing request: %d %s", visitor.status, visitor.body)
	}
}
