//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3186 as #3693 left it: a captured page's write to
// /endpoints/<name> at the platform's address is refused and named in the
// failed list, and what the browser asks before one, and a read, are answered
// as a visitor's browser is, so an endpoint that does not list the page's
// address says so. The threat model: a captured page writes nothing anywhere;
// only /endpoints/<name> is asked, as nobody; the endpoint's allowed_origins
// decide.
//
// Wire forms: manage_site capture takes site, environment and path as strings
// and steps as a list of objects ({"click": "#join"}, {"fill": "#email",
// "value": ...}, {"wait_for": ...}); the portal's capture route takes the same
// in a JSON body. handler_set kind=endpoint takes auth_mode as a string and
// allowed_origins as an array of strings. The page's writes are POSTs of a JSON
// object and of a text/plain string.

// page3186 is a sign-up page: Join posts the address as JSON to the form at
// the platform's address, as a visitor's page does, and shows its thanks.
// said holds why it did not.
const page3186 = `<!doctype html><html><body style="margin:0;background:rgb(220,0,0)"><div id="form"><input id="email" style="height:30px"><button id="join">Join</button></div><p id="said"></p>
<script>
var at = %[1]q + "/endpoints/" + %[2]q, shown = fetch(at).then(function(r){ return r.json(); }).then(function(b){ return new Promise(function(done){ setTimeout(function(){ done(b); }, 2300); }); });
shown.catch(function(){});
function finish(ok, text){ document.body.style.background = ok ? "rgb(0,170,0)" : "rgb(220,0,0)"; document.getElementById("said").textContent = text; document.body.insertAdjacentHTML("beforeend", '<p id="done">done</p>'); }
document.getElementById("join").addEventListener("click", async function(){
  try {
    var token = ""; try { token = (await shown).form_token; } catch (e) {}
    var headers = {"Content-Type": "application/json"};
    var r = await fetch(at, {method: "POST", headers: headers, body: JSON.stringify({form_token: token, t: "", email: document.getElementById("email").value})});
    var b = await r.json();
    finish(r.ok && b.confirmation === "Thanks, we have it.", r.ok ? b.confirmation : "refused " + r.status);
  } catch (e) { finish(false, String(e)); }
});</script></body></html>`

// steps3186 fills the address and presses Join.
func steps3186(email string) []map[string]any {
	return []map[string]any{{"fill": "#email", "value": email}, {"click": "#join"}, {"wait_for": "#done"}}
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
	publish3074(t, s.site, fmt.Sprintf(page3186, s.base, s.form))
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

// TestIssue3186_AnEndpointNotListingTheAddressStoresNothing: the endpoint's
// allowed_origins decide what the browser's question is answered. An address it
// does not list stores nothing, and the failed list says the endpoint does not
// answer it; a plain-text post, which a browser sends without asking first, is
// refused as any write is.
func TestIssue3186_AnEndpointNotListingTheAddressStoresNothing(t *testing.T) {
	s := newSignup3186(t, map[string]any{"auth_mode": "public", "allowed_origins": []string{"https://www.example.com"}})
	says := "does not answer requests from " + s.origin
	check := func(got seen2949, says string) {
		t.Helper()
		if reason := reason3186(got.out["failed"], "/endpoints/"+s.form); !strings.Contains(reason, says) {
			t.Errorf("failed says %q, want %q: %s", reason, says, got.failed())
		}
		if green3074(got) {
			t.Errorf("the page was answered: %v", got.out)
		}
	}
	check(s.capture3186(t, s.owner, map[string]any{}, steps3186("no@example.com")), says)

	publish3074(t, s.site, `<!doctype html><html><body style="margin:0;background:rgb(220,0,0)"><button id="join">Join</button><input id="email"><script>
document.getElementById("join").addEventListener("click", function(){
  fetch("`+s.base+`/endpoints/`+s.form+`", {method: "POST", mode: "no-cors", headers: {"Content-Type": "text/plain"}, body: JSON.stringify({email: "plain@example.com"})})
    .catch(function(){}).then(function(){ document.body.insertAdjacentHTML("beforeend", '<p id="done">done</p>'); });
});</script></body></html>`)
	check(s.capture3186(t, s.owner, map[string]any{}, steps3186("no@example.com")), "a page being captured makes no POST request")
	s.nothingStored3186(t, nil)
}

// TestIssue3186_ACapturedFormStoresNothing: a sign-up form that answers the
// page's address stores nothing when a capture submits it, on dev through the
// tool and through the portal, for its owner and an administrator, and failed
// names the POST, not what the browser asks before it.
func TestIssue3186_ACapturedFormStoresNothing(t *testing.T) {
	s := newSignup3186(t, map[string]any{"auth_mode": "public"})
	const says = "not sent: a page being captured makes no POST request"
	for _, c := range []*client{s.owner, s.admin} {
		got := s.capture3186(t, c, map[string]any{}, steps3186("no@example.com"))
		if reason := reason3186(got.out["failed"], "/endpoints/"+s.form); reason != says || green3074(got) {
			t.Errorf("failed says %q of the refused write: %v", reason, got.out)
		}
	}
	status, out := rest2559(t, keyOwner2604, http.MethodPost, s.site.path("/environments/dev/capture"), map[string]any{"path": "/", "steps": steps3186("no@example.com")})
	want2559(t, "capturing in the portal", status, http.StatusOK, out)
	if reason := reason3186(out["failed"], "/endpoints/"+s.form); reason != says {
		t.Errorf("the portal's failed says %q", reason)
	}
	s.nothingStored3186(t, nil)
}

// TestIssue3186_OnlyAnEndpointAtThePlatformsAddressIsReached: a write to the portal's API, sign-in, a preview, an
// environment's endpoint, a path that is not an endpoint's as sent, or
// another host is refused and listed as failed.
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
	got := s.capture3186(t, s.admin, map[string]any{}, steps3186("no@example.com"))
	if !green3074(got) {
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
