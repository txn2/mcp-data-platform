//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3070: every run that refuses writes judges a call as
// run_draft does, so a read by operation_id goes through in a page capture and
// in a policy, and what is not known to be a read does not.
//
// Wire forms: api_invoke_endpoint takes connection, operation_id and purpose as
// strings, headers and query_params as objects, and body as an object and as a
// string of JSON, both sent here; manage_site capture takes site and path as
// strings. The read-operations route takes method and path as strings in a JSON
// object.

// site3070 is an application's site whose page asks its endpoint for each way
// of calling an API its address names, and paints one band a call: green when
// the endpoint answered, red when it did not.
type site3070 struct {
	app            *app2696
	site, ep, conn string
	trace          string
	owner          *client
}

const page3070 = `<!doctype html><body style="margin:0"><script>
(new URLSearchParams(location.search).get("how") || "").split(",").forEach(function(how){
  var band = document.createElement("div");
  band.style.height = "100px"; band.style.background = "rgb(0,0,200)";
  document.body.appendChild(band);
  fetch("/endpoints/%s/?how=" + how).then(function(r){ return r.json().then(function(j){
    band.style.background = r.ok && j.status === 200 ? "rgb(0,170,0)" : "rgb(220,0,0)";
  }, function(){ band.style.background = "rgb(220,0,0)"; }); });
});</script></body>`

func newSite3070(t *testing.T) *site3070 {
	t.Helper()
	a := newApp2696(t)
	s := &site3070{
		app: a, ep: endpointName("acc-3070"), conn: createMultiSpecConnection(t, a.admin),
		trace: handlerNonce("t3070"), owner: connectAs(t, keyOwner2604),
	}
	id := saveEndpointScript(t, a.admin, s.ep, fmt.Sprintf(`
def handle(req):
    """Calls the API the way the query names."""
    how = req["query"].get("how", "read")
    calls = {
        "read": {"operation_id": "whoami"},
        "post": {"operation_id": "echo", "body": {"q": "x"}},
        "posttext": {"operation_id": "echo", "body": "{\"q\": \"x\"}"},
        "unknown": {"operation_id": "no-such-operation"},
        "header": {"operation_id": "whoami", "extra": {"X-HTTP-Method-Override": "DELETE"}},
        "query": {"operation_id": "whoami", "query_params": {"_method": "DELETE"}},
    }
    call = dict(calls[how])
    headers = {%q: %q + "-" + how}
    headers.update(call.pop("extra", {}))
    call["headers"] = headers
    call["connection"] = %q
    call["purpose"] = "Acceptance #3070: an endpoint that reads by operation_id."
    res = platform.call("api_invoke_endpoint", call)
    return {"json": {"status": res["status"]}}
`, handlerTraceHeader, s.trace, s.conn), sample2696)
	bindEndpoint(t, a.admin, s.ep, "", map[string]any{"endpoint": s.ep, "methods": []string{"GET"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"}})
	a.admin.application(map[string]any{"command": "add_part", "application": a.name, "kind": "script", "part_id": id})
	site := newSite2604(t, keyOwner2604, "acc3070-")
	s.site = site.name
	s.owner.call("manage_site", map[string]any{"command": "publish", "site": s.site, "note": "v1", "files": []map[string]any{
		{"path": "index.html", "content": fmt.Sprintf(page3070, s.ep)},
	}})
	a.admin.application(map[string]any{"command": "add_part", "application": a.name, "kind": "site", "part_id": s.site + "/dev", "release_mode": "coupled"})
	a.admin.application(map[string]any{"command": "release", "application": a.name, "note": "the endpoint and its page"})
	return s
}

// captured3070 draws the page over each way in hows and returns which bands
// are green, and the capture's failed list.
func (s *site3070) captured3070(t *testing.T, hows ...string) (green []bool, failed string) {
	t.Helper()
	got, refusal := capture2949(t, s.owner, map[string]any{"site": s.site, "path": "/?how=" + strings.Join(hows, ",")})
	if refusal != "" {
		t.Fatal(refusal)
	}
	for i := range hows {
		p := got.at(600, 100*i+50)
		if p.B > 100 {
			t.Errorf("%s: the page never heard from its endpoint: %v", hows[i], got.out)
		}
		green = append(green, p.G > 150 && p.R < 40)
	}
	return green, got.failed()
}

// visited3070 asks the endpoint itself, outside any capture.
func (s *site3070) visited3070(t *testing.T, how string) (int, string) {
	t.Helper()
	got := endpointRequest(t, s.app.admin.base, http.MethodGet, "/environments/dev/endpoints/"+s.ep+"/?how="+how, bearer(s.app.admin.apiKey), "")
	return got.status, got.body
}

// TestIssue3070_ACaptureReadsByOperationID: the page shows what its endpoint
// read, with nothing failed, and the same once an administrator marks an
// operation as only reading.
func TestIssue3070_ACaptureReadsByOperationID(t *testing.T) {
	s := newSite3070(t)
	since := time.Now()
	if green, failed := s.captured3070(t, "read"); !green[0] || failed != "[]" {
		t.Errorf("a GET by operation_id in a capture: shown %v, failed %s", green, failed)
	}
	waitFor(t, "the read at the upstream", func() (bool, string) {
		n := fixtureReceived(t, since, s.trace+"-read")
		return n > 0, fmt.Sprintf("%d requests", n) // the capture's, and the site tile's own draw of the page
	})

	if green, failed := s.captured3070(t, "post", "posttext"); green[0] || green[1] || !strings.Contains(failed, s.ep) {
		t.Fatalf("a POST by operation_id went ahead in a capture: shown %v, failed %s", green, failed)
	}
	if status, got := s.app.admin.rest(http.MethodPost, marks2921(s.conn), jsonBody(t, map[string]any{"method": "POST", "path": "/v1/echo"})); status != http.StatusCreated {
		t.Fatalf("marking it: %d %v", status, got)
	}
	if green, failed := s.captured3070(t, "post", "posttext"); !green[0] || !green[1] || failed != "[]" {
		t.Errorf("an operation marked as only reading, in a capture: shown %v, failed %s", green, failed)
	}
}

// TestIssue3070_WhatIsNotKnownToReadIsRefused: a POST by operation_id, an
// operation nothing resolves, and a read carrying a method override in its
// headers or its query. The upstream receives none of them, and receives the
// POST when the same endpoint is asked outside a capture.
func TestIssue3070_WhatIsNotKnownToReadIsRefused(t *testing.T) {
	s := newSite3070(t)
	since := time.Now()
	hows := []string{"post", "posttext", "unknown", "header", "query"}
	green, failed := s.captured3070(t, hows...)
	// Each is listed as failed; the list blanks the query's values (#3075),
	// so the five read the same and are counted, and the upstream's own count
	// below says which reached it.
	for i, how := range hows {
		if green[i] {
			t.Errorf("%s in a capture: shown %v, failed %s", how, green[i], failed)
		}
	}
	if n := strings.Count(failed, s.ep); n != len(hows) {
		t.Errorf("%d of %d requests listed as failed: %s", n, len(hows), failed)
	}

	if status, body := s.visited3070(t, "post"); status != http.StatusOK {
		t.Fatalf("the endpoint asked outside a capture: %d %s", status, body)
	}
	waitFor(t, "the POST at the upstream", func() (bool, string) {
		n := fixtureReceived(t, since, s.trace+"-post")
		return n > 0, fmt.Sprintf("%d requests", n)
	})
	// "-post" is also how "-posttext" starts: one request is the visitor's, and
	// the captures sent none.
	for how, want := range map[string]int{"-post": 1, "-posttext": 0, "-unknown": 0, "-header": 0, "-query": 0} {
		if n := fixtureReceived(t, since, s.trace+how); n != want {
			t.Errorf("the upstream received %d requests of %s, want %d", n, how, want)
		}
	}
}

// TestIssue3070_AVisitorIsToldNoMore: a visitor's own request to an endpoint
// that fails reads the endpoint failed, and nothing of why.
func TestIssue3070_AVisitorIsToldNoMore(t *testing.T) {
	s := newSite3070(t)
	status, body := s.visited3070(t, "unknown")
	if status != http.StatusInternalServerError || !strings.Contains(body, "the endpoint failed") {
		t.Errorf("a failing endpoint answered %d %s", status, body)
	}
	for _, told := range []string{"api_invoke_endpoint", "no-such-operation", s.conn, "refused"} {
		if strings.Contains(body, told) {
			t.Errorf("a visitor is told %q: %s", told, body)
		}
	}
}

// TestIssue3070_APolicyReadsByOperationID: a policy that looks something up by
// operation_id decides the call with what it read, and the call it denied does
// not reach the upstream. One that writes by operation_id decides nothing.
func TestIssue3070_APolicyReadsByOperationID(t *testing.T) {
	admin, owner := connect(t), connectAs(t, devOwnerAPIKey)
	conn := createMultiSpecConnection(t, admin)
	policy := func(operation string) string {
		return fmt.Sprintf(`def decide(call):
    """Looks the caller up before deciding."""
    res = platform.call("api_invoke_endpoint", {"connection": %q, "operation_id": %q, "purpose": "Acceptance #3070: a policy's own lookup."})
    return platform.deny("the lookup answered %%d for %%s" %% (res["status"], call["tool"]))
`, conn, operation)
	}
	trace := handlerNonce("t3070-policy")
	since := time.Now()

	name := handlerNonce("acc-3070-reads")
	saveHandlerScript(t, admin, name, policy("whoami"), "decide")
	bound := bindHandler(t, admin, name, "", "policy", map[string]any{"operations": []string{"PUT /v1/echo"}, "users": []string{devOwnerEmail}})
	res, text := echoPut(t, owner, trace, map[string]any{"n": 1})
	if !res.IsError || codeOf(res) != "POLICY_DENIED" || !strings.Contains(text, "the lookup answered 200") {
		t.Errorf("a policy that reads by operation_id: %s", text)
	}
	admin.handlerOff(bound["handler"])

	writes := handlerNonce("acc-3070-writes")
	saveHandlerScript(t, admin, writes, policy("echo"), "decide")
	bindHandler(t, admin, writes, "", "policy", map[string]any{"operations": []string{"PUT /v1/echo"}, "users": []string{devOwnerEmail}, "on_failure": "deny"})
	res, text = echoPut(t, owner, trace, map[string]any{"n": 2})
	if !res.IsError || strings.Contains(text, "the lookup answered") {
		t.Errorf("a policy that writes by operation_id: %s", text)
	}
	if n := fixtureReceived(t, since, trace); n != 0 {
		t.Errorf("the upstream received %d calls a policy stopped", n)
	}
}

// ---------------------------------------------------------------------------
// The capture's reason (lane B, below this line).
//
// Still to assert here: a capture's failed entry for an endpoint refused a
// write names the tool and the method as its reason, and holds nothing of the
// script's error text, its arguments or an upstream's answer.
//
// newSite3070 and captured3070(t, "post") draw such a page. The refusal leaves
// a run as *toolwrite.RefusedError, which errors.As finds; its Named() is the
// platform's own words for the tool and the method, and no text of the script.
// ---------------------------------------------------------------------------
