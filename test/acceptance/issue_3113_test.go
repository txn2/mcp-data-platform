//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3113 as #3693 left it: a page being captured writes nothing,
// on dev as anywhere: not to its own application's endpoint, not to the
// platform's address and not to another application's endpoint, through the tool
// and through the portal. What a form does is tested by calling its endpoint
// with manage_script handler_call and by a person who submits it.
//
// Wire forms: manage_site capture takes site and path as strings and steps as a
// list of objects in both forms ({"click": "#save"} and {"action": "wait_for",
// "selector": "#done"}); the portal's capture route takes the same in a JSON
// body. handler_set kind=endpoint takes methods as an array of strings;
// manage_application takes command, application, kind, part_id and release_mode
// as strings. The page's writes are POSTs of a JSON object.

const owner3113 = "asset.owner@example.com"

// site3113 is an application's site on dev whose Save button posts a note
// to its own endpoint, which would send the note on to the API fixture, and
// tries two more writes: one to the platform's address and one to another
// application's endpoint. The first band turns green when its save is answered,
// the others when theirs is not.
type site3113 struct {
	app        *app2696
	site, ep   string
	other      string
	trace      string
	owner      *client
	secret     string
	since      time.Time
	platformAt string
}

const page3113 = `<!doctype html><body style="margin:0"><button id="save" style="height:40px">Save</button>
<div id="a" style="height:100px;background:rgb(220,0,0)"></div><div id="b" style="height:100px;background:rgb(220,0,0)"></div>
<div id="c" style="height:100px;background:rgb(220,0,0)"></div><script>
function paint(id, ok){ document.getElementById(id).style.background = ok ? "rgb(0,170,0)" : "rgb(220,0,0)"; }
function post(url, body){ return fetch(url, {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)}); }
document.getElementById("save").addEventListener("click", function(){
  var own = post("/endpoints/%[1]s/", {note: %[2]q}).then(function(r){ return r.json().then(function(j){
    paint("a", r.ok && j.caller === %[3]q && j.status === 200); }); }).catch(function(){ paint("a", false); });
  var platform = post(%[4]q, {name: "nope"}).then(function(r){ paint("b", !r.ok); }, function(){ paint("b", true); });
  var other = post("/endpoints/%[5]s/", {email: "ann@example.com"}).then(function(r){ paint("c", !r.ok); }, function(){ paint("c", true); });
  Promise.all([own, platform, other]).then(function(){ var d = document.createElement("p"); d.id = "done"; d.textContent = "done"; document.body.appendChild(d); });
});</script></body>`

func newSite3113(t *testing.T) *site3113 {
	t.Helper()
	a := newApp2696(t)
	other := newApp3031(t)
	s := &site3113{
		app: a, ep: endpointName("acc-3113"), other: other.endpoint, trace: handlerNonce("t3113"),
		owner: connectAtFor(t, baseURL(), keyOwner2604, 5*time.Minute), secret: "note-3113-" + unique1579() + ` <&"/>`,
		platformAt: issue1696PortalBase(t, a.admin) + "/api/v1/portal/sites",
	}
	conn := createMultiSpecConnection(t, a.admin)
	id := saveEndpointScript(t, a.admin, s.ep, fmt.Sprintf(`
def handle(req):
    """Sends the note it is posted on to the API and says who posted it."""
    caller = req["caller"]["email"] if req["caller"] else None
    if req["method"] != "POST":
        return {"json": {"caller": caller, "status": 0}}
    res = platform.call("api_invoke_endpoint", {
        "connection": %q, "operation_id": "echo", "body": {"note": req["json"]["note"]},
        "headers": {%q: %q}, "purpose": "Acceptance #3113: a captured page's save.",
    })
    return {"json": {"caller": caller, "status": res["status"]}}

def test_a_post_sends_the_note_on():
    """A POST sends its note to the API and answers the API's status."""
    testing.answer("api_invoke_endpoint", {"operation_id": "echo"}, {"status": 200, "body": {}})
    got = handle({"params": {}, "query": {}, "caller": {"email": "ann@example.com"}, "method": "POST", "json": {"note": "n"}})
    assert.eq(got["json"], {"caller": "ann@example.com", "status": 200})
`, conn, handlerTraceHeader, s.trace), `{"params": {}, "query": {}, "caller": None, "method": "GET", "json": None}`)
	bindEndpoint(t, a.admin, s.ep, "", map[string]any{"endpoint": s.ep, "methods": []string{"GET", "POST"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"}})
	a.admin.application(map[string]any{"command": "add_part", "application": a.name, "kind": "script", "part_id": id})
	site := newSite2604(t, keyOwner2604, "acc3113-")
	s.site = site.name
	s.owner.call("manage_site", map[string]any{"command": "publish", "site": s.site, "note": "v1", "files": []map[string]any{
		{"path": "index.html", "content": fmt.Sprintf(page3113, s.ep, s.secret, owner3113, s.platformAt, s.other)},
	}})
	a.admin.application(map[string]any{"command": "add_part", "application": a.name, "kind": "site", "part_id": s.site + "/dev", "release_mode": "coupled"})
	a.admin.application(map[string]any{"command": "release", "application": a.name, "note": "the endpoint and its page"})
	s.since = time.Now().Add(-time.Second)
	return s
}

// capture3113 clicks Save in the form steps take, then reads the bands: the
// page's own save, its write to the platform's address and its write to
// another application's endpoint.
func (s *site3113) capture3113(t *testing.T, args map[string]any, steps []map[string]any) (seen2949, []string, string) {
	t.Helper()
	args["site"], args["path"], args["steps"] = s.site, "/", steps
	got, refusal := capture2949(t, s.owner, args)
	if refusal != "" {
		return seen2949{}, nil, refusal
	}
	bands := []string{}
	for i := range 3 {
		p := got.at(600, 40+100*i+50)
		bands = append(bands, map[bool]string{true: "green", false: fmt.Sprintf("red %v", p)}[p.G > 150 && p.R < 40])
	}
	return got, bands, ""
}

var steps3113 = [][]map[string]any{
	{{"click": "#save"}, {"wait_for": "#done"}},
	{{"action": "click", "selector": "#save"}, {"action": "wait_for", "selector": "#done"}},
}

// TestIssue3113_NothingIsWrittenOnDev: the page's save is refused in both forms
// a step takes and through the portal, the API receives nothing, no endpoint
// runs a POST, and no answer lists writes.
func TestIssue3113_NothingIsWrittenOnDev(t *testing.T) {
	s := newSite3113(t)
	for i, steps := range steps3113 {
		got, bands, refusal := s.capture3113(t, map[string]any{}, steps)
		if refusal != "" {
			t.Fatalf("steps form %d: %s", i+1, refusal)
		}
		if strings.HasPrefix(bands[0], "green") || bands[1] != "green" || bands[2] != "green" {
			t.Errorf("steps form %d: a write went through: %v", i+1, bands)
		}
		if _, listed := got.out["writes"]; listed {
			t.Errorf("steps form %d: the answer lists writes: %v", i+1, got.out["writes"])
		}
		if !strings.Contains(got.failed(), "a page being captured makes no POST request") && !strings.Contains(got.failed(), "writes nothing") {
			t.Errorf("steps form %d: the refused save is not said: %s", i+1, got.failed())
		}
	}
	site := &site2604{name: s.site, key: keyOwner2604}
	status, out := rest2559(t, keyOwner2604, http.MethodPost, site.path("/environments/dev/capture"), map[string]any{"path": "/", "steps": steps3113[0]})
	want2559(t, "capturing in the portal", status, http.StatusOK, out)
	time.Sleep(2 * time.Second) // the fixture's log is read once; a write would have reached it already
	if n := fixtureReceived(t, s.since, s.trace); n != 0 {
		t.Errorf("the API received %d saves from captures", n)
	}
	var posts int
	if err := devDB(t).QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE tool_name = ANY(ARRAY[$1, $2]) AND timestamp >= $3
		AND parameters->>'method' = 'POST' AND (parameters->>'status')::int < 400`, "endpoint:"+s.ep, "endpoint:"+s.other, s.since).Scan(&posts); err != nil || posts != 0 {
		t.Errorf("%d POSTs of the captures ran: %v", posts, err)
	}
}
