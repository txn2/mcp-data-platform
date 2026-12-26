//go:build integration

package acceptance

import (
	"crypto/sha256"
	"encoding/hex"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3006: a page of an environment its application signs people
// in to is captured as the account the person asking confirmed is theirs, and
// a capture returns a picture per size.
//
// Wire forms: manage_site capture takes sizes as a list of strings, with one
// entry and with several, and size as a string in other calls; both at once,
// and an unknown entry, are refused. POST /api/v1/portal/sites/{site}/
// environments/{environment}/capture takes sizes as a JSON list of strings.
// GET and DELETE .../capture-account take no body. /_auth/app/capture is an
// HTTP GET and a form POST whose account is a string, with and without each
// sign-in's cookie and with Sec-Fetch-Site same-origin, same-site and
// cross-site.

// person3006 is the dev realm's administrator, whose persona reaches
// manage_site. The stack's admin API key acts as the same person;
// keyOther3006 is an administrator who is somebody else.
const (
	keyOther3006    = "acme-setup-key"
	pathConfirm3006 = "/_auth/app/capture"
	emailPerson3006 = "admin@example.com"
	passPerson3006  = "admin-password"
)

// page3006 turns green when the page and its endpoint see dana signed in and
// the page's own POST is refused, blue when they see somebody else.
func page3006(endpoint string) string {
	return `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"></head><body><h1>` + marker2878 + `</h1><script>
(async function(){
  var me = await (await fetch("/endpoints/` + endpoint + `/")).json();
  var viewer = await (await fetch("/_viewer")).json();
  var post = await fetch("/endpoints/` + endpoint + `/", {method: "POST", body: "{}"});
  var dana = me.caller && me.caller.email === "` + emailDana2878 + `" && viewer.email === me.caller.email;
  document.body.style.background = dana && post.status === 405 && !document.cookie ? "rgb(0,170,0)" : "rgb(0,0,220)";
})();</script></body></html>`
}

// app3006 is an application whose dev signs people in with its own provider
// and serves page3006.
func app3006(t *testing.T, prefix string) *app2878 {
	t.Helper()
	a := newApp2878(t, prefix, []string{"dev"}, []string{"dev"})
	a.admin.call("manage_site", map[string]any{"command": "publish", "site": a.site.name, "note": "the signed-in page", "files": []map[string]any{{"path": "index.html", "content": page3006(a.api)}}})
	a.admin.call("manage_application", map[string]any{"command": "release", "application": a.name, "note": "the signed-in page"})
	return a
}

// person3006 is a person's own client: a key they issued themselves, so the
// platform knows them as it does in their browser.
func person3006(t *testing.T) *client {
	t.Helper()
	s := issue1759Session(t, emailPerson3006, passPerson3006)
	name := issue1759Name("3006")
	key := issue1759CreateOwn(t, s, name)
	t.Cleanup(func() { issue1759DeleteOwn(t, issue1759SignIn(t, emailPerson3006, passPerson3006), name) })
	return connectAs(t, key)
}

// confirmPage3006 walks the person's browser, signed in to the application,
// to the confirm page: the portal's handoff and back. It returns the browser's
// cookies and the page.
func confirmPage3006(t *testing.T, host, session string) (map[string]string, pageResponse) {
	t.Helper()
	start := onHost(t, host, http.MethodGet, pathConfirm3006, session2878(session), "")
	state := cookieOf2517(start.header, "site_state")
	loc, err := url.Parse(start.header.Get("Location"))
	if err != nil || state == "" || start.status != http.StatusFound || !strings.HasSuffix(loc.Path, "/sites/handoff") {
		t.Fatalf("the confirm page did not ask for a platform sign-in: %d %v", start.status, start.header)
	}
	hc := browserSignIn(t, baseURL(), emailPerson3006, passPerson3006)
	manual := &http.Client{Jar: hc.Jar, Timeout: hc.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := manual.Get(baseURL() + loc.RequestURI()) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("the portal handoff: %v", err)
	}
	_ = res.Body.Close()
	back, err := url.Parse(res.Header.Get("Location"))
	if err != nil || res.StatusCode != http.StatusFound || back.Hostname() != host {
		t.Fatalf("the handoff answered %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	done := onHost(t, host, http.MethodGet, back.RequestURI(), map[string]string{"Cookie": "site_state=" + state + "; " + cookieSession2878 + "=" + session}, "")
	viewer := cookieOf2517(done.header, "site_viewer")
	if viewer == "" || done.header.Get("Location") != pathConfirm3006 {
		t.Fatalf("the handoff did not come back to the confirm page: %d %v %s", done.status, done.header, done.body)
	}
	both := map[string]string{"Cookie": cookieSession2878 + "=" + session + "; site_viewer=" + viewer}
	return both, onHost(t, host, http.MethodGet, pathConfirm3006, both, "")
}

// press3006 posts the confirm page's form from the given origin.
func press3006(t *testing.T, host string, cookies map[string]string, site, account string) pageResponse {
	t.Helper()
	h := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Sec-Fetch-Site": site, "Sec-Fetch-Mode": "navigate"}
	for k, v := range cookies {
		h[k] = v
	}
	return onHost(t, host, http.MethodPost, pathConfirm3006, h, url.Values{"account": {account}}.Encode())
}

func account3006(t *testing.T, page pageResponse) string {
	t.Helper()
	m := regexp.MustCompile(`name="account" value="([^"]+)"`).FindStringSubmatch(page.body)
	if page.status != http.StatusOK || m == nil || !strings.Contains(page.body, emailDana2878) || !strings.Contains(page.body, emailPerson3006) {
		t.Fatalf("the confirm page does not name both accounts: %d %s", page.status, page.body)
	}
	return html.UnescapeString(m[1])
}

// confirm3006 confirms dana's account as the person's and returns dana's
// session cookie.
func confirm3006(t *testing.T, host string) string {
	t.Helper()
	session := signedIn2878(t, host, emailDana2878).session
	cookies, page := confirmPage3006(t, host, session)
	if r := press3006(t, host, cookies, "same-origin", account3006(t, page)); r.status != http.StatusOK || !strings.Contains(r.body, "Screenshots now use this account") {
		t.Fatalf("confirming: %d %s", r.status, r.body)
	}
	return session
}

// colour3006 is whom a captured page saw: "dana" or "somebody else".
func colour3006(got captured2980, i int) string {
	b := got.pics[i].Bounds()
	if r, g, _, _ := got.pics[i].At(b.Dx()/2, b.Dy()-20).RGBA(); g>>8 > 150 && r>>8 < 40 {
		return "dana"
	}
	return "somebody else"
}

// TestIssue3006_ACaptureSeesTheConfirmedAccount: the picture is the page as
// dana sees it at every size asked for, a write from the page is refused, the
// endpoint's audit row names dana, and the session reaches nothing that can be
// read and is not kept alive by the capture.
func TestIssue3006_ACaptureSeesTheConfirmedAccount(t *testing.T) {
	a := app3006(t, "acc3006-me-")
	host, person := a.site.host("dev"), person3006(t)
	session := confirm3006(t, host)
	sum := sha256.Sum256([]byte(session))
	idHash := hex.EncodeToString(sum[:])
	db := platformDB2402(t)
	var subject string
	var seen, after time.Time
	const row = `SELECT subject, last_seen_at FROM application_sessions WHERE id_hash = $1`
	if err := db.QueryRowContext(t.Context(), row, idHash).Scan(&subject, &seen); err != nil {
		t.Fatal(err)
	}

	since := time.Now().Add(-time.Second)
	got, refusal := captureSite3066(t, person, map[string]any{"site": a.site.name, "environment": "dev", "sizes": []string{"phone", "desktop"}})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if len(got.pics) != 2 || got.pics[0].Bounds().Dx() != 390 || got.pics[1].Bounds().Dx() != 1280 {
		t.Fatalf("not a phone's and a desktop's picture: %v", got.out)
	}
	for i := range got.pics {
		if who := colour3006(got, i); who != "dana" {
			t.Errorf("picture %d is the page as %s sees it: %v", i+1, who, got.out)
		}
	}
	status, portal := person.rest(http.MethodPost, a.site.path("/environments/dev/capture"), strings.NewReader(`{"sizes":["phone","tablet"]}`))
	if pics, _ := portal["pictures"].([]any); status != http.StatusOK || len(pics) != 2 {
		t.Errorf("the portal's capture: %d %.400s", status, asJSON(portal))
	}

	pollUntil2518(t, func() (pageResponse, bool) {
		var rows int
		err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE source = 'endpoint' AND timestamp >= $1 AND parameters->>'endpoint' = $2
			AND parameters->>'page_capture' = 'true' AND parameters->>'caller_issuer' = $3 AND parameters->>'caller_subject' = $4`, since, a.api, issuer2878(), subject).Scan(&rows)
		return pageResponse{body: "the capture's endpoint audit rows naming dana"}, err == nil && rows > 0
	})
	if err := db.QueryRowContext(t.Context(), row, idHash).Scan(&subject, &after); err != nil || !after.Equal(seen) {
		t.Errorf("a capture kept the session alive: %v then %v, %v", seen, after, err)
	}
	for what, secret := range map[string]string{"the session cookie": session, "the session's id": idHash} {
		if strings.Contains(asJSON(got.out), secret) || strings.Contains(asJSON(portal), secret) {
			t.Errorf("a capture's answer holds %s", what)
		}
		var n int
		if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs a WHERE a.timestamp > now() - interval '1 hour' AND a::text LIKE '%' || $1 || '%'`, secret).Scan(&n); err != nil || n != 0 {
			t.Errorf("%d audit rows hold %s: %v", n, what, err)
		}
		searchLogs2518(t, secret)
	}
	neverStored2878(t, "the session cookie", session)
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM application_capture_accounts c WHERE c::text LIKE '%' || $1 || '%' OR c::text LIKE '%' || $2 || '%'`, session, idHash).Scan(&n); err != nil || n != 0 {
		t.Errorf("the confirmed account holds the session: %d %v", n, err)
	}
}

// TestIssue3006_WithoutTheAccountSignedInThereIsNoPicture: before confirming,
// for somebody else while dana is signed in, once dana's session ends and once
// the person removes the account, the capture is refused naming the
// application's sign-in and the address to go to.
func TestIssue3006_WithoutTheAccountSignedInThereIsNoPicture(t *testing.T) {
	a := app3006(t, "acc3006-no-")
	host, person := a.site.host("dev"), person3006(t)
	refused := func(what string, c *client, says string) {
		t.Helper()
		got, refusal := captureSite3066(t, c, map[string]any{"site": a.site.name, "environment": "dev"})
		if len(got.pics) != 0 || !strings.Contains(refusal, "signs people in through its application") || !strings.Contains(refusal, says) || !strings.Contains(refusal, host) || !strings.Contains(refusal, pathConfirm3006) {
			t.Errorf("%s: %d pictures, %q", what, len(got.pics), refusal)
		}
	}
	account := func() map[string]any {
		t.Helper()
		status, got := person.rest(http.MethodGet, a.site.path("/environments/dev/capture-account"), nil)
		want2559(t, "reading the account", status, http.StatusOK, got)
		return got
	}

	refused("nothing confirmed", person, "you have not confirmed one")
	if got := account(); got["needed"] != true || got["confirmed"] != false || !strings.HasSuffix(strings.Trim(asString2878(got["address"]), "\""), pathConfirm3006) {
		t.Errorf("the account before it is confirmed: %v", got)
	}

	confirm3006(t, host)
	if got := account(); got["confirmed"] != true || got["signed_in"] != true || got["email"] != emailDana2878 {
		t.Errorf("the confirmed account: %v", got)
	}
	refused("another person, while the account is signed in", connectAs(t, keyOther3006), "you have not confirmed one")
	if status, got := rest2559(t, keyOther3006, http.MethodGet, a.site.path("/environments/dev/capture-account"), nil); status != http.StatusOK || got["confirmed"] != false || strings.Contains(asJSON(got), emailDana2878) {
		t.Errorf("an administrator reads another person's account: %d %v", status, got)
	}

	a.admin.callText2878("manage_application", map[string]any{"command": "end_sessions", "application": a.name, "environment": "dev"})
	refused("the session ended", person, "is not signed in there now")

	signedIn2878(t, host, emailDana2878)
	if got, refusal := captureSite3066(t, person, map[string]any{"site": a.site.name, "environment": "dev"}); refusal != "" || colour3006(got, 0) != "dana" {
		t.Errorf("signed in again, the confirmation still stands: %s", refusal)
	}
	if status, got := person.rest(http.MethodDelete, a.site.path("/environments/dev/capture-account"), nil); status != http.StatusNoContent {
		t.Errorf("removing the account: %d %v", status, got)
	}
	refused("the account removed", person, "you have not confirmed one")
}

// TestIssue3006_OnlyThePersonConfirms: the page needs both sign-ins, and only
// its own form, showing the accounts signed in now, confirms.
func TestIssue3006_OnlyThePersonConfirms(t *testing.T) {
	a := app3006(t, "acc3006-own-")
	host := a.site.host("dev")
	if r := onHost(t, host, http.MethodGet, pathConfirm3006, nil, ""); r.status != http.StatusFound || !strings.HasPrefix(r.header.Get("Location"), pathStart2878) {
		t.Errorf("signed in to nothing: %d %v", r.status, r.header)
	}
	session := signedIn2878(t, host, emailDana2878).session
	cookies, page := confirmPage3006(t, host, session)
	account := account3006(t, page)
	for _, tc := range []struct {
		what, site, account string
		cookies             map[string]string
		status              int
	}{
		{"another site's form", "cross-site", account, cookies, http.StatusForbidden},
		{"a sibling site's form", "same-site", account, cookies, http.StatusForbidden},
		{"no platform sign-in", "same-origin", account, session2878(session), http.StatusUnauthorized},
		{"no application sign-in", "same-origin", account, map[string]string{"Cookie": strings.Split(cookies["Cookie"], "; ")[1]}, http.StatusUnauthorized},
		{"other accounts than the page showed", "same-origin", "0000", cookies, http.StatusConflict},
	} {
		if r := press3006(t, host, tc.cookies, tc.site, tc.account); r.status != tc.status {
			t.Errorf("%s: %d %s", tc.what, r.status, r.body)
		}
	}
	var n int
	if err := platformDB2402(t).QueryRowContext(t.Context(), `SELECT count(*) FROM application_capture_accounts c JOIN applications a ON a.id = c.application_id WHERE a.name = $1`, a.name).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d accounts were confirmed without the person: %v", n, err)
	}
	// The platform sign-in taken for the page opens nothing else there.
	if r := onHost(t, host, http.MethodGet, "/", map[string]string{"Cookie": strings.Split(cookies["Cookie"], "; ")[1]}, ""); r.status != http.StatusFound || !strings.HasPrefix(r.header.Get("Location"), pathStart2878) {
		t.Errorf("a platform sign-in opened the application's page: %d %s", r.status, r.body)
	}
}

// TestIssue3006_SizesAreRefusedByName: a site that signs nobody in takes one
// size in the list, and refuses an unknown size and both arguments at once.
func TestIssue3006_SizesAreRefusedByName(t *testing.T) {
	s := site2949(t, keyOwner2604)
	c := connectAs(t, keyOwner2604)
	if got, refusal := captureSite3066(t, c, map[string]any{"site": s.name, "sizes": []string{"tablet"}}); refusal != "" || len(got.pics) != 1 || got.pics[0].Bounds().Dx() != 820 || got.pics[0].Bounds().Dy() != 1180 {
		t.Errorf("one size in the list: %s %v", refusal, got.out)
	}
	if _, refusal := captureSite3066(t, c, map[string]any{"site": s.name, "sizes": []string{"phone", "watch"}}); !strings.Contains(refusal, "tablet") {
		t.Errorf("an unknown size: %q", refusal)
	}
	if _, refusal := captureSite3066(t, c, map[string]any{"site": s.name, "size": "phone", "sizes": []string{"desktop"}}); !strings.Contains(refusal, "sizes") {
		t.Errorf("size and sizes together: %q", refusal)
	}
}
