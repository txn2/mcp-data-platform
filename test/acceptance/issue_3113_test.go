//go:build integration

package acceptance

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3113: manage_site capture with allow_writes on the site's
// default environment, dev, lets the page's writes to its own application's
// endpoints run as the caller, and lists each write with its endpoint and
// status; every other write is still refused. The threat model: a write runs
// only as the person capturing, only to an endpoint of the environment's own
// application, which they could call themselves, and is audited as their
// call; prod writes nothing; the list carries no request body, so what a page
// sends (a fill step's text included) is never in the answer.
//
// Wire forms: manage_site capture takes site, environment and path as
// strings, allow_writes as a boolean (sent true, false and left out) and
// steps as a list of objects in both forms ({"click": "#save"} and
// {"action": "wait_for", "selector": "#done"}). handler_set kind=endpoint
// takes methods as an array of strings; manage_application takes command,
// application, kind, part_id and release_mode as strings. The page's writes
// are POSTs of a JSON object.

const owner3113 = "asset.owner@example.com"

// site3113 is an application's site on dev whose Save button posts a note
// to its own endpoint, which sends the note on to the API fixture, and tries
// two writes it must not make: one to the platform's address and one to
// another application's endpoint. Each paints a band: green when the write
// went as it should, red otherwise.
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

// TestIssue3113_ASaveOnDevWritesAndIsListed: with allow_writes the page's
// save runs as the caller, reaches the API, and is listed with its endpoint
// and status; the writes to the platform's address and to another
// application's endpoint are refused; the note the page sent is nowhere in
// the answer.
func TestIssue3113_ASaveOnDevWritesAndIsListed(t *testing.T) {
	s := newSite3113(t)
	for i, steps := range steps3113 {
		got, bands, refusal := s.capture3113(t, map[string]any{"allow_writes": true}, steps)
		if refusal != "" {
			t.Fatalf("steps form %d: %s", i+1, refusal)
		}
		if strings.Join(bands, ",") != "green,green,green" {
			t.Errorf("steps form %d: own save, platform write, other application: %v", i+1, bands)
		}
		var writes []map[string]any
		raw, _ := json.Marshal(got.out["writes"])
		_ = json.Unmarshal(raw, &writes)
		own := 0
		for _, w := range writes {
			if w["endpoint"] == "/endpoints/"+s.ep+"/" && w["method"] == "POST" && w["status"] == float64(200) {
				own++
			}
			if strings.Contains(asString(w["endpoint"]), s.other) && w["status"] == float64(200) {
				t.Errorf("another application's endpoint answered a write: %v", w)
			}
		}
		if own == 0 {
			t.Errorf("steps form %d: the save is not listed: %s", i+1, raw)
		}
		answer, _ := json.Marshal(got.out)
		for form, v := range map[string]string{
			"as written": s.secret, "base64": base64.StdEncoding.EncodeToString([]byte(s.secret)), "hex": hex.EncodeToString([]byte(s.secret)),
			"url-escaped": url.QueryEscape(s.secret), "json-escaped": strings.Trim(asJSON(s.secret), `"`),
		} {
			if strings.Contains(string(answer), v) {
				t.Errorf("the note the page sent is in the answer, %s", form)
			}
		}
	}
	waitFor(t, "the saves at the API", func() (bool, string) {
		n := fixtureReceived(t, s.since, s.trace)
		return n >= len(steps3113), fmt.Sprintf("%d requests", n)
	})
	var asCaller, other int
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && asCaller < len(steps3113); time.Sleep(time.Second) {
		_ = devDB(t).QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE tool_name = $1 AND timestamp >= $2
			AND parameters->>'caller' = $3`, "endpoint:"+s.ep, s.since, owner3113).Scan(&asCaller)
	}
	_ = devDB(t).QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE tool_name = $1 AND timestamp >= $2`, "endpoint:"+s.other, s.since).Scan(&other)
	if asCaller < len(steps3113) || other != 0 {
		t.Errorf("the saves are audited as the caller %d times; the other application's endpoint ran %d times", asCaller, other)
	}
}

// TestIssue3113_WithoutAllowWritesNothingIsWritten: allow_writes false or
// left out refuses the save as today, and the API receives nothing.
func TestIssue3113_WithoutAllowWritesNothingIsWritten(t *testing.T) {
	s := newSite3113(t)
	for _, args := range []map[string]any{{"allow_writes": false}, {}} {
		got, bands, refusal := s.capture3113(t, args, steps3113[0])
		if refusal != "" {
			t.Fatal(refusal)
		}
		if strings.HasPrefix(bands[0], "green") || asJSON(got.out["writes"]) != "[]" {
			t.Errorf("%v: the save went through: %v %s", args, bands, asJSON(got.out["writes"]))
		}
	}
	time.Sleep(2 * time.Second) // the fixture's log is read once; a write would have reached it already
	if n := fixtureReceived(t, s.since, s.trace); n != 0 {
		t.Errorf("the API received %d saves from captures that write nothing", n)
	}
}

// TestIssue3113_ProdIsRefused: allow_writes on prod is refused naming the
// rule, nothing is drawn and nothing written.
func TestIssue3113_ProdIsRefused(t *testing.T) {
	s := newSite3113(t)
	_, _, refusal := s.capture3113(t, map[string]any{"allow_writes": true, "environment": "prod"}, steps3113[0])
	if !strings.Contains(refusal, "only on the site's default environment, dev") {
		t.Errorf("allow_writes on prod: %q", refusal)
	}
	if n := fixtureReceived(t, s.since, s.trace); n != 0 {
		t.Errorf("the API received %d saves", n)
	}
}
