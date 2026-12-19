//go:build integration

package acceptance

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3186: manage_site capture with allow_writes on dev sends a
// page's write to /endpoints/<name> at the platform's address as a visitor's
// browser sends it, and lists it. The threat model: the page reaches nothing
// an anonymous visitor's browser could not reach from it; the write is sent
// as nobody, also when an administrator captures; the endpoint's
// allowed_origins, bot check, rate and body limits decide; only
// /endpoints/<name> is reachable; a redirect is the page's to follow and is
// vetted again; what the page sends is in no answer, log or audit row of the
// capture.
//
// Wire forms: manage_site capture takes site, environment and path as
// strings, allow_writes as a boolean (sent true, false and left out) and
// steps as a list of objects in both forms ({"click": "#join"} and
// {"action": "click", "selector": "#join"}, {"fill": "#email", "value": ...}
// and {"action": "fill", ...}); the portal's capture route takes the same in
// a JSON body. handler_set kind=endpoint takes auth_mode as a string,
// allowed_origins and methods as arrays of strings, rate_limit and
// max_body_bytes as numbers. The page's writes are POSTs of a JSON object and
// of a text/plain string.

// page3186 is a sign-up page: Join posts the address as JSON to the form at
// the platform's address, as a visitor's page does, and shows its thanks.
// said holds why it did not.
const page3186 = `<!doctype html><html><body style="margin:0;background:rgb(220,0,0)"><div id="form"><input id="email" style="height:30px"><button id="join">Join</button></div><p id="said"></p>
<script src="%[1]s/botcheck/solver.js"></script><script>
var at = %[1]q + "/endpoints/" + %[2]q, checked = %[3]t, shown = fetch(at).then(function(r){ return r.json(); }).then(function(b){ return new Promise(function(done){ setTimeout(function(){ done(b); }, 2300); }); });
shown.catch(function(){});
function finish(ok, text){ document.body.style.background = ok ? "rgb(0,170,0)" : "rgb(220,0,0)"; document.getElementById("said").textContent = text; document.body.insertAdjacentHTML("beforeend", '<p id="done">done</p>'); }
document.getElementById("join").addEventListener("click", async function(){
  try {
    var token = ""; try { token = (await shown).form_token; } catch (e) {}
    var headers = {"Content-Type": "application/json"};
    if (checked) headers["X-Bot-Check"] = await PlatformBotCheck.answer(%[2]q, {base: %[1]q});
    var r = await fetch(at, {method: "POST", headers: headers, body: JSON.stringify({form_token: token, t: "", email: document.getElementById("email").value})});
    var b = await r.json();
    finish(r.ok && b.confirmation === "Thanks, we have it.", r.ok ? b.confirmation : "refused " + r.status);
  } catch (e) { finish(false, String(e)); }
});</script></body></html>`

// steps3186 fills the address and presses Join, in both forms of a step.
func steps3186(email string) [][]map[string]any {
	return [][]map[string]any{
		{{"fill": "#email", "value": email}, {"click": "#join"}, {"wait_for": "#done"}},
		{{"action": "fill", "selector": "#email", "value": email}, {"action": "click", "selector": "#join"}, {"action": "wait_for", "selector": "#done"}},
	}
}

// signup3186 is a static site in no application, published with page3186 for
// a form bound with access. allowed_origins lists the site's dev address
// unless access names its own.
type signup3186 struct {
	admin, owner *client
	site         *site2604
	origin, base string
	form, table  string
	since        time.Time
}

func newSignup3186(t *testing.T, access map[string]any) *signup3186 {
	t.Helper()
	s := &signup3186{admin: connectFor(t, 5*time.Minute), owner: connectAtFor(t, baseURL(), keyOwner2604, 5*time.Minute), site: newSite2604(t, keyOwner2604, "acc3186-")}
	s.base, s.origin = issue1696PortalBase(t, s.admin), origin3074(t, s.owner, s.site)
	bind := map[string]any{"allowed_origins": []string{s.origin}}
	for k, v := range access {
		bind[k] = v
	}
	s.form, s.table = bindForm(t, s.admin, "acc-3186", formFields, bind)
	publish3074(t, s.site, fmt.Sprintf(page3186, s.base, s.form, bind["auth_mode"] == "bot_check"))
	s.since = time.Now().Add(-time.Second)
	return s
}

// capture3186 captures the sign-up page as c, after steps.
func (s *signup3186) capture3186(t *testing.T, c *client, args map[string]any, steps []map[string]any) seen2949 {
	t.Helper()
	args["site"], args["path"], args["steps"] = s.site.name, "/", steps
	got, refusal := capture2949(t, c, args)
	if refusal != "" {
		t.Fatal(refusal)
	}
	return got
}

// stored3186 fails unless the form's table holds want rows.
func (s *signup3186) stored3186(t *testing.T, want int) []formRow {
	t.Helper()
	rows := formRows(t, s.admin, s.table, want)
	if len(rows) != want {
		t.Errorf("%s holds %d submissions, want %d: %v", s.table, len(rows), want, rows)
	}
	return rows
}

// nothingStored3186 fails if a capture stored a submission. A row lands
// moments after it is accepted, so it submits one of its own as header signs
// it in and reads the table once that one, sent after every capture, is there.
func (s *signup3186) nothingStored3186(t *testing.T, header http.Header) {
	t.Helper()
	shown := showForm(t, s.admin.base, s.form, "", header)
	shown.waitToFill()
	last := "last." + unique1579() + "@example.com"
	if status, out := submitForm(t, s.admin.base, s.form, shown.fields(map[string]string{"email": last}), true, header); status != http.StatusOK {
		t.Fatalf("submitting the form directly: %d %v", status, out)
	}
	if rows := s.stored3186(t, 1); len(rows) == 1 && rows[0].values()["email"] != last {
		t.Errorf("a capture stored %v", rows[0].values())
	}
	s.accepted3186(t, 1)
}

// accepted3186 waits for want accepted POSTs among the form's audit rows
// since the test began, fails on more, and returns how many had a caller.
func (s *signup3186) accepted3186(t *testing.T, want int) (asSomeone int) {
	t.Helper()
	waitFor(t, "the form's audit rows", func() (bool, string) {
		var ran int
		if err := devDB(t).QueryRowContext(t.Context(), `SELECT count(*), count(*) FILTER (WHERE coalesce(parameters->>'caller', '') <> '')
			FROM audit_logs WHERE tool_name = $1 AND timestamp >= $2 AND parameters->>'method' = 'POST' AND (parameters->>'status')::int < 400`,
			"endpoint:"+s.form, s.since).Scan(&ran, &asSomeone); err != nil {
			t.Fatal(err)
		}
		if ran > want {
			t.Fatalf("the form accepted %d submissions, want %d", ran, want)
		}
		return ran == want, fmt.Sprintf("%d accepted, want %d", ran, want)
	})
	return asSomeone
}

// writes3186 is the writes a capture lists, each as "POST /endpoints/x 200".
func writes3186(v any) []string {
	out := []string{}
	for _, w := range failedEntries3074(v) {
		out = append(out, fmt.Sprintf("%v %v %v", w["method"], w["endpoint"], w["status"]))
	}
	return out
}

// reason3186 is why the failed list says the address ending in suffix did
// not load, "" for one it does not list.
func reason3186(failed any, suffix string) string {
	for _, f := range failedEntries3074(failed) {
		if strings.HasSuffix(asString(f["url"]), suffix) {
			return asString(f["reason"])
		}
	}
	return ""
}

// forms3186 is v in each form it could be written in.
func forms3186(v string) []string {
	return []string{v, base64.StdEncoding.EncodeToString([]byte(v)), hex.EncodeToString([]byte(v)), url.QueryEscape(v), strings.Trim(asJSON(v), `"`)}
}

// TestIssue3186_AFormAtThePlatformsAddressIsSubmitted: with allow_writes the
// page's submission is stored once per capture and it shows its thanks;
// writes lists the endpoint and its status and no preflight, through
// manage_site in both step forms and through the portal's route; the run has
// no caller, and what was typed is in no answer, audit row of the capture or
// log.
func TestIssue3186_AFormAtThePlatformsAddressIsSubmitted(t *testing.T) {
	s := newSignup3186(t, map[string]any{"auth_mode": "public"})
	marks := logMarks3186(t)
	typed := []string{}
	want := []string{"POST /endpoints/" + s.form + " 200"}
	for i, c := range []*client{s.owner, s.admin} {
		email := fmt.Sprintf("pat+%d.%s@example.com", i, unique1579())
		typed = append(typed, email)
		got := s.capture3186(t, c, map[string]any{"allow_writes": true}, steps3186(email)[i])
		if !green3074(got) || got.failed() != "[]" {
			t.Errorf("capture %d: the page did not show its thanks, or listed what failed: %v", i+1, got.out)
		}
		if w := writes3186(got.out["writes"]); fmt.Sprint(w) != fmt.Sprint(want) {
			t.Errorf("capture %d lists the writes %v, want %v", i+1, w, want)
		}
		refuse3186(t, "manage_site's answer", asJSON(got.out), typed)
	}
	portal := "lee." + unique1579() + "@example.com"
	typed = append(typed, portal)
	status, out := rest2559(t, keyOwner2604, http.MethodPost, s.site.path("/environments/dev/capture"), map[string]any{"path": "/", "allow_writes": true, "steps": steps3186(portal)[0]})
	want2559(t, "capturing in the portal", status, http.StatusOK, out)
	if w := writes3186(out["writes"]); fmt.Sprint(w) != fmt.Sprint(want) {
		t.Errorf("the portal's capture lists the writes %v, want %v", w, want)
	}
	delete(out, "image")
	refuse3186(t, "the portal's answer", asJSON(out), typed)

	stored := map[string]bool{}
	for _, r := range s.stored3186(t, len(typed)) {
		stored[asString(r.values()["email"])] = true
		if r.payload["submitter"] != nil {
			t.Errorf("a captured page's submission names who captured: %v", r.payload["submitter"])
		}
	}
	for _, email := range typed {
		if !stored[email] {
			t.Errorf("%s was not stored", email)
		}
	}
	if as := s.accepted3186(t, len(typed)); as != 0 {
		t.Errorf("%d of the captures' submissions had a caller", as)
	}
	for _, email := range typed {
		for _, form := range forms3186(email) {
			var rows int
			if err := devDB(t).QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs a WHERE a.timestamp >= $1 AND a.tool_name <> 'trino_query'
				AND strpos(row_to_json(a)::text, $2) > 0`, s.since, form).Scan(&rows); err != nil || rows != 0 {
				t.Errorf("%d audit rows hold what was typed as %q: %v", rows, form, err)
			}
		}
	}
	for f, data := range logsSince3186(t, marks) {
		refuse3186(t, f, data, typed)
	}
}

// refuse3186 fails for each form of each value text holds.
func refuse3186(t *testing.T, where, text string, values []string) {
	t.Helper()
	for _, v := range values {
		for _, form := range forms3186(v) {
			if strings.Contains(text, form) {
				t.Errorf("%s holds what the page sent, as %q", where, form)
			}
		}
	}
}

// replicaLogs3186 is the running replicas' logs, as #2363's search names them.
func replicaLogs3186(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, key := range []string{"DEV_AIR_LOG", "DEV_AIR_B_LOG"} {
		if v := os.Getenv(key); v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		t.Fatal("no replica log to read; `make acceptance` loads DEV_AIR_LOG from dev/.dev-ports.env")
	}
	return out
}

// logMarks3186 is how long each replica's log is now.
func logMarks3186(t *testing.T) map[string]int64 {
	t.Helper()
	marks := map[string]int64{}
	for _, f := range replicaLogs3186(t) {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		marks[f] = info.Size()
	}
	return marks
}

// logsSince3186 is what each replica's log gained since marks.
func logsSince3186(t *testing.T, marks map[string]int64) map[string]string {
	t.Helper()
	out := map[string]string{}
	for f, mark := range marks {
		data, err := os.ReadFile(f) // #nosec G304 -- the dev stack's own log
		if err != nil {
			t.Fatal(err)
		}
		out[f] = string(data[min(mark, int64(len(data))):])
	}
	return out
}

// TestIssue3186_AnEndpointNotListingTheAddressStoresNothing: the endpoint's
// allowed_origins decide. An address it does not list stores nothing, the
// failed list says the endpoint does not answer it, and no write is listed;
// a plain-text post, which a browser sends without asking first, stores
// nothing either.
func TestIssue3186_AnEndpointNotListingTheAddressStoresNothing(t *testing.T) {
	s := newSignup3186(t, map[string]any{"auth_mode": "public", "allowed_origins": []string{"https://www.example.com"}})
	says := "does not answer requests from " + s.origin
	check := func(got seen2949) {
		t.Helper()
		if reason := reason3186(got.out["failed"], "/endpoints/"+s.form); !strings.Contains(reason, says) {
			t.Errorf("failed says %q, want that the endpoint %s: %s", reason, says, got.failed())
		}
		if green3074(got) || asJSON(got.out["writes"]) != "[]" {
			t.Errorf("the page was answered: %v", got.out)
		}
	}
	check(s.capture3186(t, s.owner, map[string]any{"allow_writes": true}, steps3186("no@example.com")[0]))

	publish3074(t, s.site, `<!doctype html><html><body style="margin:0;background:rgb(220,0,0)"><button id="join">Join</button><input id="email"><script>
document.getElementById("join").addEventListener("click", function(){
  fetch("`+s.base+`/endpoints/`+s.form+`", {method: "POST", mode: "no-cors", headers: {"Content-Type": "text/plain"}, body: JSON.stringify({email: "plain@example.com"})})
    .catch(function(){}).then(function(){ document.body.insertAdjacentHTML("beforeend", '<p id="done">done</p>'); });
});</script></body></html>`)
	check(s.capture3186(t, s.owner, map[string]any{"allow_writes": true}, steps3186("no@example.com")[0]))
	s.nothingStored3186(t, nil)
}

// TestIssue3186_ASignedInFormAnswersNoOne: an authenticated form answers the
// page's write as it answers someone not signed in, also when an
// administrator captures, and stores nothing.
func TestIssue3186_ASignedInFormAnswersNoOne(t *testing.T) {
	s := newSignup3186(t, map[string]any{"auth_mode": "authenticated", "callers": []string{"*"}})
	for _, c := range []*client{s.admin, s.owner} {
		got := s.capture3186(t, c, map[string]any{"allow_writes": true}, steps3186("who@example.com")[0])
		if w := writes3186(got.out["writes"]); fmt.Sprint(w) != fmt.Sprintf("[POST /endpoints/%s 401]", s.form) {
			t.Errorf("the write was answered %v, want 401", w)
		}
		if green3074(got) {
			t.Error("the page showed its thanks")
		}
	}
	s.nothingStored3186(t, bearer(devOwnerAPIKey))
}

// TestIssue3186_WithoutAllowWritesNothingIsStored: allow_writes false or left
// out stores nothing, and failed names the POST, not what the browser asks
// before it; on prod allow_writes is refused.
func TestIssue3186_WithoutAllowWritesNothingIsStored(t *testing.T) {
	s := newSignup3186(t, map[string]any{"auth_mode": "public"})
	for _, args := range []map[string]any{{"allow_writes": false}, {}} {
		got := s.capture3186(t, s.owner, args, steps3186("no@example.com")[0])
		if reason := reason3186(got.out["failed"], "/endpoints/"+s.form); reason != "not sent: a page being captured makes no POST request" {
			t.Errorf("failed says %q of the refused write: %s", reason, got.failed())
		}
		if asJSON(got.out["writes"]) != "[]" || green3074(got) {
			t.Errorf("the write was made: %v", got.out)
		}
	}
	_, refusal := capture2949(t, s.owner, map[string]any{"site": s.site.name, "environment": "prod", "path": "/", "allow_writes": true, "steps": steps3186("no@example.com")[0]})
	if !strings.Contains(refusal, "only on the site's default environment, dev") {
		t.Errorf("allow_writes on prod: %q", refusal)
	}
	s.nothingStored3186(t, nil)
}

// TestIssue3186_OnlyAnEndpointAtThePlatformsAddressIsReached: with
// allow_writes a write to the portal's API, sign-in, a preview, an
// environment's endpoint, a path that is not an endpoint's as sent, or
// another host is refused and listed as failed; none is listed as written.
func TestIssue3186_OnlyAnEndpointAtThePlatformsAddressIsReached(t *testing.T) {
	s := newSignup3186(t, map[string]any{"auth_mode": "public"})
	targets := []string{
		s.base + "/api/v1/portal/sites", s.base + "/portal/auth/login", s.base + "/endpoints/_preview/" + s.form, s.base + "/environments/dev/endpoints/" + s.form,
		s.base + "/endpoints/" + s.form + "/..%2f..%2fapi%2fv1%2fportal%2fsites", s.base + "/endpoints/../api/v1/admin/users", "https://www.example.com/endpoints/" + s.form,
	}
	publish3074(t, s.site, `<!doctype html><html><body style="margin:0;background:rgb(220,0,0)"><button id="join">Join</button><input id="email"><script>
document.getElementById("join").addEventListener("click", async function(){
  var answered = 0;
  for (var to of `+asJSON(targets)+`) { for (var type of ["application/json", "text/plain"]) {
    try { if ((await fetch(to, {method: "POST", headers: {"Content-Type": type}, body: "{}"})).ok) answered++; } catch (e) {}
  } }
  document.body.style.background = answered ? "rgb(220,0,0)" : "rgb(0,170,0)";
  document.body.insertAdjacentHTML("beforeend", '<p id="done">done</p>');
});</script></body></html>`)
	got := s.capture3186(t, s.admin, map[string]any{"allow_writes": true}, steps3186("no@example.com")[0])
	if !green3074(got) || asJSON(got.out["writes"]) != "[]" {
		t.Errorf("a write was answered: %v", got.out)
	}
	for _, to := range targets {
		u, err := url.Parse(to)
		if err != nil {
			t.Fatal(err)
		}
		suffix := u.EscapedPath()
		if strings.Contains(suffix, "/../") {
			suffix = "/api/v1/admin/users" // what a browser sends for it
		}
		if reason := reason3186(got.out["failed"], suffix); !strings.Contains(reason, "not sent: a page being captured makes no") {
			t.Errorf("%s: failed says %q: %s", to, reason, got.failed())
		}
	}
	s.nothingStored3186(t, nil)
}

// TestIssue3186_TheBotCheckApplies: a form with a bot check stores the
// submission of a page that answers the check as a visitor's does, and
// refuses one that does not.
func TestIssue3186_TheBotCheckApplies(t *testing.T) {
	check := putBotCheck(t, connect(t), map[string]any{"provider": "pow"})
	s := newSignup3186(t, map[string]any{"auth_mode": "bot_check", "bot_check": check, "checked_methods": []string{"POST"}})
	got := s.capture3186(t, s.owner, map[string]any{"allow_writes": true}, steps3186("checked@example.com")[0])
	if w := writes3186(got.out["writes"]); !green3074(got) || fmt.Sprint(w) != fmt.Sprintf("[POST /endpoints/%s 200]", s.form) {
		t.Errorf("the page that answers its check: %v %v", w, got.out)
	}
	publish3074(t, s.site, fmt.Sprintf(page3186, s.base, s.form, false))
	got = s.capture3186(t, s.owner, map[string]any{"allow_writes": true}, steps3186("unchecked@example.com")[0])
	if w := writes3186(got.out["writes"]); green3074(got) || fmt.Sprint(w) != fmt.Sprintf("[POST /endpoints/%s 403]", s.form) {
		t.Errorf("the page that answers no check: %v %v", w, got.out)
	}
	if rows := s.stored3186(t, 1); len(rows) == 1 && rows[0].values()["email"] != "checked@example.com" {
		t.Errorf("the form stored %v", rows[0].values())
	}
}

// TestIssue3186_TheLimitsApplyAndARedirectIsVetted: the endpoint's body and
// rate limits answer the page's writes, each listed with the status it got;
// a redirect the endpoint answers is followed by the page alone, and where it
// leads outside /endpoints/ it is refused.
func TestIssue3186_TheLimitsApplyAndARedirectIsVetted(t *testing.T) {
	admin, owner := connect(t), connectAtFor(t, baseURL(), keyOwner2604, 3*time.Minute)
	base := issue1696PortalBase(t, admin)
	site := newSite2604(t, keyOwner2604, "acc3186-limit-")
	origin := origin3074(t, owner, site)
	bind := func(prefix, handler string, more map[string]any) string {
		name := endpointName(prefix)
		saveEndpointScript(t, admin, name, handler, `{"params": {}, "query": {}, "caller": None}`)
		args := map[string]any{"endpoint": name, "methods": []string{"POST"}, "auth_mode": "public", "allowed_origins": []string{origin}}
		for k, v := range more {
			args[k] = v
		}
		bindEndpoint(t, admin, name, "", args)
		return name
	}
	limited := bind("acc-3186-limited", "\ndef handle(req):\n    \"\"\"Answers.\"\"\"\n    return {\"json\": {\"ok\": True}}\n", map[string]any{"rate_limit": 2, "caller_rate_limit": 2, "max_body_bytes": 64})
	hop := bind("acc-3186-hop", "\ndef handle(req):\n    \"\"\"Sends the caller on.\"\"\"\n    return {\"status\": 307, \"headers\": {\"Location\": \"/api/v1/portal/sites\"}, \"body\": \"\"}\n", nil)
	publish3074(t, site, `<!doctype html><html><body style="margin:0"><button id="join">Join</button><input id="email"><script>
function post(name, body){ return fetch("`+base+`/endpoints/" + name, {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)}).catch(function(){}); }
document.getElementById("join").addEventListener("click", async function(){
  await post("`+limited+`", {big: "x".repeat(500)}); await post("`+limited+`", {}); await post("`+limited+`", {}); await post("`+hop+`", {});
  document.body.insertAdjacentHTML("beforeend", '<p id="done">done</p>');
});</script></body></html>`)
	got, refusal := capture2949(t, owner, map[string]any{"site": site.name, "path": "/", "allow_writes": true, "steps": steps3186("x@example.com")[0]})
	if refusal != "" {
		t.Fatal(refusal)
	}
	want := []string{"POST /endpoints/" + limited + " 413", "POST /endpoints/" + limited + " 200", "POST /endpoints/" + limited + " 429", "POST /endpoints/" + hop + " 307"}
	if w := writes3186(got.out["writes"]); fmt.Sprint(w) != fmt.Sprint(want) {
		t.Errorf("the writes are %v, want %v", w, want)
	}
	if reason := reason3186(got.out["failed"], "/api/v1/portal/sites"); !strings.Contains(reason, "not sent: a page being captured makes no") {
		t.Errorf("where the redirect leads: failed says %q: %s", reason, got.failed())
	}
}

// TestIssue3186_ThePortalListsItBesideThePagesOwnWrites: an application's
// page that saves to its own endpoint and posts to the platform's address
// lists both in the portal's capture, its own as the person's and the other
// as no one's.
func TestIssue3186_ThePortalListsItBesideThePagesOwnWrites(t *testing.T) {
	s := newSite3113(t)
	site := &site2604{name: s.site, key: keyOwner2604}
	form, _ := bindForm(t, s.app.admin, "acc-3186-both", formFields, map[string]any{"auth_mode": "public", "allowed_origins": []string{origin3074(t, s.owner, site)}})
	at := issue1696PortalBase(t, s.app.admin) + "/endpoints/" + form
	publish3074(t, site, fmt.Sprintf(page3113, s.ep, s.secret, owner3113, at, s.other))
	s.app.admin.application(map[string]any{"command": "release", "application": s.app.name, "note": "the page posts to a form"})
	status, out := rest2559(t, keyOwner2604, http.MethodPost, site.path("/environments/dev/capture"), map[string]any{"path": "/", "allow_writes": true, "steps": steps3113[0]})
	want2559(t, "capturing in the portal", status, http.StatusOK, out)
	listed := strings.Join(writes3186(out["writes"]), "\n")
	if !strings.Contains(listed, "POST /endpoints/"+s.ep+"/ 200") || !strings.Contains(listed, "POST /endpoints/"+form+" 4") {
		t.Errorf("the portal's capture lists:\n%s", listed)
	}
}

// TestIssue3186_AReadFromAnUnlistedAddressIsNamed: a page that reads an
// endpoint not listing its address is given nothing, as in a visitor's
// browser, and failed says why; from an address it lists the read answers and
// failed is empty. One form lists dev's address alone, and both environments
// serve the same page.
func TestIssue3186_AReadFromAnUnlistedAddressIsNamed(t *testing.T) {
	s := newSignup3186(t, map[string]any{"auth_mode": "public"})
	publish3074(t, s.site, `<!doctype html><html><body style="margin:0;background:rgb(220,0,0)"><script>
fetch("`+s.base+`/endpoints/`+s.form+`").then(function(r){ if (r.ok) document.body.style.background = "rgb(0,170,0)"; }, function(){});
</script></body></html>`)
	s.site.promote(t, "dev", "prod")
	main := strings.Replace(s.origin, s.site.host("dev"), s.site.host(""), 1)
	for env, want := range map[string]string{"dev": "", "prod": "this endpoint does not answer requests from " + main} {
		got := s.capture3186(t, s.owner, map[string]any{"environment": env}, []map[string]any{})
		if green3074(got) != (want == "") {
			t.Errorf("%s: whether the page read the answer is %v", env, green3074(got))
		}
		if reason := reason3186(got.out["failed"], "/endpoints/"+s.form); reason != want {
			t.Errorf("%s: failed says %q, want %q: %s", env, reason, want, got.failed())
		}
	}
}
