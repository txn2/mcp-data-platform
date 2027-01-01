//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/desktop"
	"github.com/txn2/mcp-data-platform/internal/desktop/desktoptest"
)

// Acceptance for #3720: what the platform gives the desktop app, against the
// stack's two replicas and its Keycloak. The setup page, the question in the
// browser and the portal inside the app are read in Chromium by
// ui/e2e/desktop-app.
//
// A person of their own is made at Keycloak for each criterion, so that one
// can be disabled, or given a role, beside the rest of the suite. Time is moved
// by moving what the database holds back by it.
//
// "The upgrade test passes with the new table" is make upgrade-test, which runs
// the last release and this build on one database. Here the tables are read as
// every other criterion uses them.
//
// Wire forms: the app's bodies are objects of strings ({code, verifier} and
// {credential}), sent as application/json; the same is sent as text/plain and
// as a form, which are refused. The browser's are {token}. The start takes
// strings in its query.

const (
	realm3720    = "mcp-platform"
	session3720  = "/portal/auth/desktop/session"
	renew3720    = "/portal/auth/desktop/renew"
	end3720      = "/portal/auth/desktop/end"
	me3720       = "/api/v1/portal/me"
	devices3720  = "/api/v1/portal/desktop/devices"
	password3720 = "a password of 3720"
)

// ---- Keycloak ----

// keycloak3720 asks Keycloak's admin API. Anything but a success fails.
func keycloak3720(t *testing.T, method, path string, body any) desktoptest.Answer {
	t.Helper()
	c := desktoptest.NewClient(t)
	res := c.Ask(http.MethodPost, issue1759KeycloakBase()+"/realms/master/protocol/openid-connect/token",
		url.Values{"grant_type": {"password"}, "client_id": {"admin-cli"}, "username": {"admin"}, "password": {"admin"}}.Encode(),
		"Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		Access string `json:"access_token"`
	}
	res.JSON(t, &token)
	res = c.Ask(method, issue1759KeycloakBase()+"/admin/realms/"+realm3720+path, body, "Authorization", "Bearer "+token.Access)
	if res.Status >= http.StatusMultipleChoices {
		t.Fatalf("Keycloak answers %s %s with %d: %s", method, path, res.Status, res.Body)
	}
	return res
}

type person3720 struct{ id, email string }

// newPerson3720 is somebody at Keycloak with the given roles, who may have
// offline access, until the test ends.
func newPerson3720(t *testing.T, name string, roles ...string) person3720 {
	t.Helper()
	p := person3720{email: fmt.Sprintf("%s-3720-%s@example.com", strings.ToLower(name), unique1579())}
	res := keycloak3720(t, http.MethodPost, "/users", map[string]any{
		"username": p.email, "email": p.email, "firstName": name, "lastName": "Of 3720", "enabled": true, "emailVerified": true,
		"credentials": []map[string]any{{"type": "password", "value": password3720, "temporary": false}},
	})
	at := res.Header.Get("Location")
	p.id = at[strings.LastIndex(at, "/")+1:]
	t.Cleanup(func() { keycloak3720(t, http.MethodDelete, "/users/"+p.id, nil) })
	p.gets(t, append(roles, "offline_access")...)
	return p
}

func (p person3720) gets(t *testing.T, roles ...string) {
	t.Helper()
	list := make([]json.RawMessage, 0, len(roles))
	for _, role := range roles {
		list = append(list, json.RawMessage(keycloak3720(t, http.MethodGet, "/roles/"+role, nil).Body))
	}
	keycloak3720(t, http.MethodPost, "/users/"+p.id+"/role-mappings/realm", list)
}

// rotation3720 has Keycloak replace a refresh token each time it is used, and
// end the sign-in when an old one comes back, until the test ends.
func rotation3720(t *testing.T) {
	t.Helper()
	var before struct {
		Revoke bool `json:"revokeRefreshToken"`
		Reuse  int  `json:"refreshTokenMaxReuse"`
	}
	keycloak3720(t, http.MethodGet, "", nil).JSON(t, &before)
	set := func(revoke bool, reuse int) {
		keycloak3720(t, http.MethodPut, "", map[string]any{"revokeRefreshToken": revoke, "refreshTokenMaxReuse": reuse})
	}
	set(true, 0)
	t.Cleanup(func() { set(before.Revoke, before.Reuse) })
}

// pauseKeycloak3720 stops Keycloak where it is, until the test ends.
func pauseKeycloak3720(t *testing.T) {
	t.Helper()
	container := os.Getenv("ISSUE_3720_KEYCLOAK_CONTAINER")
	if container == "" {
		container = "acme-dev-keycloak"
	}
	docker := func(action string) {
		if out, err := exec.Command("docker", action, container).CombinedOutput(); err != nil { // #nosec G204 -- the dev stack's own Keycloak
			t.Errorf("docker %s %s: %v\n%s", action, container, err, out)
		}
	}
	docker("pause")
	t.Cleanup(func() { docker("unpause") })
}

// ---- a sign-in ----

// stack3720 is where each step of a sign-in goes: to the replicas in turn.
type stack3720 struct {
	t      *testing.T
	bases  []string
	public string
	n      int
}

func newStack3720(t *testing.T) *stack3720 {
	t.Helper()
	s := &stack3720{t: t}
	for _, r := range replicas(t) {
		s.bases = append(s.bases, r.base)
	}
	var branding struct {
		Desktop struct {
			Enabled bool
			URL     string
		}
	}
	desktoptest.NewClient(t).Ask(http.MethodGet, s.next()+"/api/v1/admin/public/branding", nil).JSON(t, &branding)
	if !branding.Desktop.Enabled || branding.Desktop.URL == "" {
		t.Fatalf("the stack does not offer the desktop app: %+v", branding)
	}
	s.public = branding.Desktop.URL
	return s
}

// next is the replica the next request goes to: never the one before.
func (s *stack3720) next() string {
	s.n++
	return s.bases[s.n%len(s.bases)]
}

var form3720 = regexp.MustCompile(`<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`)

// follows opens an address as a browser does, signs who in where Keycloak
// asks, and answers the page of the platform it ends on. Each request to the
// platform goes to the next replica.
func (s *stack3720) follows(browser *desktoptest.Client, address string, who person3720) *url.URL {
	s.t.Helper()
	idp, err := url.Parse(issue1759KeycloakBase())
	if err != nil {
		s.t.Fatal(err)
	}
	asked := false
	for range 20 {
		at, err := url.Parse(address)
		if err != nil {
			s.t.Fatal(err)
		}
		if at.Host != idp.Host {
			if at.Path == desktop.SignInPage || at.Path == "/portal/" || at.Path == desktop.SetupPage {
				return at
			}
			next, _ := url.Parse(s.next())
			at.Scheme, at.Host = next.Scheme, next.Host
		}
		res := browser.Ask(http.MethodGet, at.String(), nil)
		for res.Header.Get("Location") == "" {
			form := form3720.FindStringSubmatch(res.Body)
			if form == nil || asked {
				s.t.Fatalf("%s answered %d and leads nowhere: %.600s", at.Path, res.Status, res.Body)
			}
			asked = true
			res = browser.Ask(http.MethodPost, html.UnescapeString(form[1]), url.Values{"username": {who.email}, "password": {password3720}}.Encode(), "Content-Type", "application/x-www-form-urlencoded")
		}
		to, err := at.Parse(res.Header.Get("Location"))
		if err != nil {
			s.t.Fatal(err)
		}
		address = to.String()
	}
	s.t.Fatal("the browser was sent on twenty times")
	return nil
}

func (s *stack3720) question(browser *desktoptest.Client) desktop.Question {
	s.t.Helper()
	var q desktop.Question
	browser.Ask(http.MethodGet, s.next()+"/portal/auth/desktop/request", nil).JSON(s.t, &q)
	return q
}

// code is what the app is opened with after who said yes in the browser.
func (s *stack3720) code(browser *desktoptest.Client, attempt desktoptest.Attempt, who person3720) string {
	s.t.Helper()
	if at := s.follows(browser, s.public+attempt.Path(), who); at.Path != desktop.SignInPage {
		s.t.Fatalf("the sign-in ends at %s", at)
	}
	return s.yes(browser, attempt, who)
}

func (s *stack3720) yes(browser *desktoptest.Client, attempt desktoptest.Attempt, who person3720) string {
	s.t.Helper()
	q := s.question(browser)
	if q.State != "ask" || q.Email != who.email || q.Device != attempt.Device {
		s.t.Fatalf("the page asks about %+v", q)
	}
	res := browser.Ask(http.MethodPost, s.next()+"/portal/auth/desktop/confirm", map[string]string{"token": q.Token}, "Origin", s.public)
	if res.Status != http.StatusOK {
		s.t.Fatalf("a yes is answered %d: %s", res.Status, res.Body)
	}
	var opened desktop.Opened
	res.JSON(s.t, &opened)
	link, err := url.Parse(opened.Open)
	if err != nil {
		s.t.Fatal(err)
	}
	in := link.Query()
	if link.Scheme != "plexara" || link.Host != "auth" || in.Get("v") != "1" || in.Get("url") != s.public || in.Get("state") != attempt.State {
		s.t.Fatalf("the app is opened with %s", strings.ReplaceAll(opened.Open, in.Get("code"), "[code]"))
	}
	return in.Get("code")
}

// signedIn is an app signed in as who, and its credential.
func (s *stack3720) signedIn(browser *desktoptest.Client, who person3720) (app *desktoptest.Client, credential string) {
	s.t.Helper()
	app = desktoptest.App(s.t)
	attempt := desktoptest.NewAttempt("laptop-of-3720")
	code := s.code(browser, attempt, who)
	return app, s.credential(app.Ask(http.MethodPost, s.next()+session3720, map[string]string{"code": code, "verifier": attempt.Verifier}))
}

func (s *stack3720) credential(res desktoptest.Answer) string {
	s.t.Helper()
	if res.Status != http.StatusOK {
		s.t.Fatalf("no session: %d %s", res.Status, res.Body)
	}
	var c desktop.Credentials
	res.JSON(s.t, &c)
	return c.Credential
}

func (s *stack3720) renew(app *desktoptest.Client, credential string) desktoptest.Answer {
	s.t.Helper()
	return app.Ask(http.MethodPost, s.next()+renew3720, desktop.Credentials{Credential: credential})
}

type profile3720 struct {
	Email   string
	Persona string
	Roles   []string
	CSRF    string `json:"csrf_token"`
}

// me is who the platform says a client is, on every replica.
func (s *stack3720) me(c *desktoptest.Client) (who profile3720, status int) {
	s.t.Helper()
	for _, base := range s.bases {
		res := c.Ask(http.MethodGet, base+me3720, nil)
		if res.Status != http.StatusOK {
			return profile3720{}, res.Status
		}
		res.JSON(s.t, &who)
	}
	return who, http.StatusOK
}

func (s *stack3720) isIn(c *desktoptest.Client, who person3720) profile3720 {
	s.t.Helper()
	got, status := s.me(c)
	if status != http.StatusOK || got.Email != who.email {
		s.t.Fatalf("/me answers %d as %q, not as %s", status, got.Email, who.email)
	}
	return got
}

func (s *stack3720) isOut(c *desktoptest.Client) {
	s.t.Helper()
	if got, status := s.me(c); status != http.StatusUnauthorized {
		s.t.Fatalf("/me answers %d as %q, after the sign-in ended", status, got.Email)
	}
}

// moved changes the records of one person's sign-ins, as time would.
func moved3720(t *testing.T, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("postgres", issue1694DevDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("%s changed %d records", query, n)
	}
}

// ---- the criteria ----

// A client that follows the flow as the app does ends with a session that
// reads /me as the person who signed in. Start, callback, question, answer,
// exchange and renewal each reach another replica than the step before.
func TestIssue3720_TheAppSignsInOverBothReplicas(t *testing.T) {
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	app, credential := s.signedIn(desktoptest.NewClient(t), ana)
	s.isIn(app, ana)
	res := s.renew(app, credential)
	if next := s.credential(res); next == credential {
		t.Error("a renewal gives the same credential")
	}
	for _, c := range res.Cookies {
		if !c.HttpOnly || c.MaxAge > 900 || c.MaxAge < 60 {
			t.Errorf("the session cookie: HttpOnly %t, %d seconds", c.HttpOnly, c.MaxAge)
		}
	}
	s.isIn(app, ana)
	var list struct{ Devices []desktop.Device }
	app.Ask(http.MethodGet, s.next()+devices3720, nil).JSON(t, &list)
	if len(list.Devices) != 1 || list.Devices[0].Name != "laptop-of-3720" || list.Devices[0].System != "macOS" {
		t.Errorf("their computers: %+v", list.Devices)
	}
}

// A code is refused the second time, after sixty seconds, and with a verifier
// that is not its own.
func TestIssue3720_ACodeWorksOnce(t *testing.T) {
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	browser, app := desktoptest.NewClient(t), desktoptest.App(t)
	exchange := func(code, verifier string) desktoptest.Answer {
		return app.Ask(http.MethodPost, s.next()+session3720, map[string]string{"code": code, "verifier": verifier})
	}
	attempt := desktoptest.NewAttempt("laptop")
	code := s.code(browser, attempt, ana)
	s.credential(exchange(code, attempt.Verifier))
	for name, again := range map[string]func() (string, string){
		"the second time": func() (string, string) { return code, attempt.Verifier },
		"with another verifier": func() (string, string) {
			a := desktoptest.NewAttempt("laptop")
			return s.code(browser, a, ana), attempt.Verifier
		},
		"after sixty seconds": func() (string, string) {
			a := desktoptest.NewAttempt("laptop")
			c := s.code(browser, a, ana)
			moved3720(t, `UPDATE desktop_sign_ins SET expires_at = expires_at - interval '60 seconds' WHERE state = $1`, a.State)
			return c, a.Verifier
		},
	} {
		if res := exchange(again()); res.Status != http.StatusUnauthorized || len(res.Cookies) != 0 {
			t.Errorf("%s a code is answered %d with %d cookies: %s", name, res.Status, len(res.Cookies), res.Body)
		}
	}
}

// The browser's own session at the portal is the same before and after, also
// when somebody else signs in for the app.
func TestIssue3720_TheBrowserKeepsItsSession(t *testing.T) {
	s := newStack3720(t)
	ana, sam := newPerson3720(t, "Ana", "dp_analyst"), newPerson3720(t, "Sam", "dp_engineer")
	browser := desktoptest.NewClient(t)
	s.follows(browser, s.public+"/portal/auth/login", ana)
	s.isIn(browser, ana)
	before := browser.Cookie(s.public+"/portal/", "mcp_session")

	own, _ := s.signedIn(browser, ana)
	s.isIn(own, ana)

	// Somebody else signs in at Keycloak in this browser, for the app alone.
	attempt := desktoptest.NewAttempt("laptop")
	s.follows(browser, s.public+attempt.Path(), ana)
	other := s.question(browser).Other
	if to, err := url.Parse(other); err != nil || to.Host != "" || to.Query().Get("account") != "other" {
		t.Fatalf("another account is chosen at %q", other)
	}
	browser.ForgetAt(issue1759KeycloakBase() + "/realms/" + realm3720 + "/") // the person signs out there
	s.follows(browser, s.public+other, sam)
	app := desktoptest.App(t)
	s.credential(app.Ask(http.MethodPost, s.next()+session3720, map[string]string{"code": s.yes(browser, attempt, sam), "verifier": attempt.Verifier}))
	s.isIn(app, sam)

	if after := browser.Cookie(s.public+"/portal/", "mcp_session"); before == "" || after != before {
		t.Error("the browser's session cookie is another one")
	}
	s.isIn(browser, ana)
}

// With the cookie gone, a renewal gives a working one, and roles changed at
// Keycloak apply after it.
func TestIssue3720_ARenewalReadsTheRolesAgain(t *testing.T) {
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	app, credential := s.signedIn(desktoptest.NewClient(t), ana)
	before := s.isIn(app, ana)
	app.Forget()
	s.isOut(app)
	ana.gets(t, "dp_admin")
	s.credential(s.renew(app, credential))
	if after := s.isIn(app, ana); after.Persona == before.Persona {
		t.Errorf("the persona is still %q with the role dp_admin", after.Persona)
	}
}

// A person who is disabled at Keycloak is out of the app at the next renewal.
func TestIssue3720_ADisabledPersonIsOut(t *testing.T) {
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	app, credential := s.signedIn(desktoptest.NewClient(t), ana)
	keycloak3720(t, http.MethodPut, "/users/"+ana.id, map[string]any{"enabled": false})
	if res := s.renew(app, credential); res.Status != http.StatusUnauthorized || len(res.Cookies) != 0 {
		t.Fatalf("a renewal for a disabled person is answered %d: %s", res.Status, res.Body)
	}
	pollUntil(t, "the app to be out on both replicas", time.Minute, func() (bool, string) {
		_, status := s.me(app)
		return status == http.StatusUnauthorized, fmt.Sprint(status)
	})
}

// With Keycloak stopped a session goes on until auth.browser_session.ttl (eight
// hours) after Keycloak last answered, and then ends.
func TestIssue3720_WithKeycloakStoppedASessionGoesOnToTheLimit(t *testing.T) {
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	app, credential := s.signedIn(desktoptest.NewClient(t), ana)
	hours := func(n int) {
		moved3720(t, `UPDATE desktop_sessions SET provider_answered_at = provider_answered_at - make_interval(hours => $2) WHERE email = $1`, ana.email, n)
	}
	t.Run("while it is stopped", func(t *testing.T) {
		pauseKeycloak3720(t)
		credential = s.credential(s.renew(app, credential))
		hours(7)
		credential = s.credential(s.renew(app, credential))
		s.isIn(app, ana)
		hours(1)
		if res := s.renew(app, credential); res.Status != http.StatusUnauthorized {
			t.Errorf("eight hours after Keycloak answered, a renewal is answered %d: %s", res.Status, res.Body)
		}
	})
	if res := s.renew(app, credential); res.Status != http.StatusUnauthorized {
		t.Errorf("the session is back with Keycloak: %d", res.Status)
	}
}

// Two renewals at the same moment both leave the person signed in, also when
// Keycloak replaces each refresh token it is given.
func TestIssue3720_RenewalsAtTheSameMoment(t *testing.T) {
	rotation3720(t)
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	_, credential := s.signedIn(desktoptest.NewClient(t), ana)
	for round := range 3 {
		apps := []*desktoptest.Client{desktoptest.App(t), desktoptest.App(t)}
		var answers [2]desktoptest.Answer
		var wg sync.WaitGroup
		for i, app := range apps {
			wg.Go(func() {
				answers[i] = app.Ask(http.MethodPost, s.bases[i%len(s.bases)]+renew3720, desktop.Credentials{Credential: credential})
			})
		}
		wg.Wait()
		for i, res := range answers {
			s.credential(res)
			s.isIn(apps[i], ana)
		}
		credential = s.credential(answers[round%2])
	}
}

// The credential before the last one is accepted as long as its successor was
// not used, since the answer that brought that one may have been lost. One
// that is two generations old ends the session.
func TestIssue3720_AnOldCredentialEndsTheSession(t *testing.T) {
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	app, first := s.signedIn(desktoptest.NewClient(t), ana)
	s.credential(s.renew(app, first)) // the answer never arrived
	moved3720(t, `UPDATE desktop_sessions SET renewed_at = renewed_at - interval '10 hours' WHERE email = $1`, ana.email)
	second := s.credential(s.renew(app, first))
	third := s.credential(s.renew(app, second))
	if res := s.renew(app, first); res.Status != http.StatusUnauthorized {
		t.Fatalf("a credential two generations old is answered %d", res.Status)
	}
	if res := s.renew(app, third); res.Status != http.StatusUnauthorized {
		t.Errorf("the session goes on after an old credential was used: %d", res.Status)
	}
}

// A computer that is removed, by its person or by an administrator, is out
// within fifteen minutes, and its renewal is refused at once.
func TestIssue3720_ARemovedComputerIsOut(t *testing.T) {
	admin := connect(t)
	for name, remove := range map[string]func(s *stack3720, app *desktoptest.Client, ana person3720, id string) int{
		"by the person": func(s *stack3720, app *desktoptest.Client, ana person3720, id string) int {
			return app.Ask(http.MethodDelete, s.next()+devices3720+"/"+id, nil, "X-CSRF-Token", s.isIn(app, ana).CSRF).Status
		},
		"by an administrator": func(_ *stack3720, _ *desktoptest.Client, ana person3720, id string) int {
			status, _ := admin.rest(http.MethodDelete, "/api/v1/admin/people/"+url.PathEscape(ana.email)+"/devices/"+id, http.NoBody)
			return status
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStack3720(t)
			ana := newPerson3720(t, "Ana", "dp_analyst")
			app, credential := s.signedIn(desktoptest.NewClient(t), ana)
			stays, _ := s.signedIn(desktoptest.NewClient(t), ana)
			out := admin.got("/api/v1/admin/people/" + url.PathEscape(ana.email) + "/devices")
			list := rows(t, out, "devices")
			if len(list) != 2 {
				t.Fatalf("their computers: %v", out)
			}
			// The one signed in first was used longest ago, or they are the same age.
			id, _ := list[1]["id"].(string)
			if status := remove(s, stays, ana, id); status != http.StatusNoContent {
				t.Fatalf("the removal is answered %d", status)
			}
			if res := s.renew(app, credential); res.Status != http.StatusUnauthorized {
				t.Errorf("a renewal of a removed computer is answered %d", res.Status)
			}
			pollUntil(t, "the removed computer to be out", 2*time.Minute, func() (bool, string) {
				_, status := s.me(app)
				return status == http.StatusUnauthorized, fmt.Sprint(status)
			})
			s.isIn(stays, ana)
		})
	}
}

// Signing out in the app leaves the browser signed in, at the portal and at
// Keycloak. With the cookie ended, the credential signs the app out.
func TestIssue3720_SigningOutInTheAppLeavesTheBrowser(t *testing.T) {
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	browser := desktoptest.NewClient(t)
	s.follows(browser, s.public+"/portal/auth/login", ana)
	app, credential := s.signedIn(browser, ana)
	second, later := s.signedIn(browser, ana)

	res := app.Ask(http.MethodGet, s.next()+"/portal/auth/logout", nil)
	if res.Status != http.StatusNoContent || res.Header.Get("Location") != "" {
		t.Fatalf("the sign-out is answered %d and leads to %q", res.Status, res.Header.Get("Location"))
	}
	if res = s.renew(app, credential); res.Status != http.StatusUnauthorized {
		t.Errorf("a renewal after the sign-out is answered %d", res.Status)
	}
	second.Forget()
	for i, want := range []int{http.StatusNoContent, http.StatusUnauthorized} {
		res = second.Ask(http.MethodPost, s.next()+end3720, desktop.Credentials{Credential: later})
		if res.Status != want || strings.Contains(res.Body, ana.email) {
			t.Errorf("the end by credential, number %d, is answered %d: %s", i+1, res.Status, res.Body)
		}
	}
	s.isIn(browser, ana)
	// Keycloak asks for no password: follows would have to give the wrong one.
	s.follows(browser, s.public+"/portal/auth/login", person3720{email: "nobody@example.com"})
	s.isIn(browser, ana)
}

// A page of another origin cannot set a session through the new routes.
func TestIssue3720_AnotherOriginSetsNoSession(t *testing.T) {
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	app, credential := s.signedIn(desktoptest.NewClient(t), ana)
	attempt := desktoptest.NewAttempt("laptop")
	code := s.code(desktoptest.NewClient(t), attempt, ana)
	const elsewhere, header = "https://elsewhere.example.com", desktop.AppHeader
	for name, headers := range map[string][]string{
		"a form":                      {"Origin", elsewhere, "Content-Type", "application/x-www-form-urlencoded"},
		"a form that writes JSON":     {"Origin", elsewhere, "Content-Type", "text/plain"},
		"a sandboxed page's form":     {"Origin", "null", "Content-Type", "text/plain"},
		"a script":                    {"Origin", elsewhere},
		"a script with the header":    {"Origin", elsewhere, header, "1"},
		"a request without an origin": {},
	} {
		for route, body := range map[string]any{
			session3720: map[string]string{"code": code, "verifier": attempt.Verifier},
			renew3720:   desktop.Credentials{Credential: credential},
			end3720:     desktop.Credentials{Credential: credential},
		} {
			res := desktoptest.NewClient(t).Ask(http.MethodPost, s.next()+route, body, headers...)
			if (res.Status != http.StatusForbidden && res.Status != http.StatusUnsupportedMediaType) || len(res.Cookies) != 0 {
				t.Errorf("%s at %s is answered %d with %d cookies", name, route, res.Status, len(res.Cookies))
			}
		}
	}
	// None of it used anything up.
	s.credential(s.renew(app, credential))
	s.credential(app.Ask(http.MethodPost, s.next()+session3720, map[string]string{"code": code, "verifier": attempt.Verifier}))
}

// The logs, the audit records and the whole database hold no code, verifier,
// credential or refresh token in plain text.
func TestIssue3720_NoSecretIsInALogARecordOrTheDatabase(t *testing.T) {
	s := newStack3720(t)
	ana := newPerson3720(t, "Ana", "dp_analyst")
	browser, app := desktoptest.NewClient(t), desktoptest.App(t)
	attempt := desktoptest.NewAttempt("laptop")
	code := s.code(browser, attempt, ana)
	secrets := []string{code, attempt.Verifier}
	asked := map[string]string{"code": code, "verifier": attempt.Verifier}
	credential := s.credential(app.Ask(http.MethodPost, s.next()+session3720, asked))
	app.Ask(http.MethodPost, s.next()+session3720, asked) // refused
	for range 2 {
		secrets = append(secrets, credential, credential[strings.Index(credential, ".")+1:], app.Cookie(s.public+"/", "mcp_session"))
		credential = s.credential(s.renew(app, credential))
	}
	s.renew(app, secrets[2]) // refused, and ends the session
	last, kept := s.signedIn(browser, ana)
	secrets = append(secrets, kept, last.Cookie(s.public+"/", "mcp_session"))
	waiting := desktoptest.NewAttempt("laptop")
	secrets = append(secrets, s.code(browser, waiting, ana), waiting.Verifier)

	places := map[string]string{"the logs": readLogs2546(t), "the database": dump3720(t)}
	for place, sign := range map[string]string{"the logs": "desktop app: a computer was signed in", "the database": ana.email} {
		if !strings.Contains(places[place], sign) {
			t.Fatalf("%s: the sign-in is not in it", place)
		}
	}
	for i, secret := range secrets {
		if len(secret) < 20 {
			t.Fatalf("secret %d is %d characters long", i, len(secret))
		}
		for place, text := range places {
			if strings.Contains(text, secret) {
				t.Errorf("%s holds secret %d in plain text", place, i)
			}
		}
	}
	// Keycloak's refresh token is seen by nobody but the platform, so its record
	// is read: encrypted, or not there.
	db, err := sql.Open("postgres", issue1694DevDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var tokens, sealed int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*), count(*) FILTER (WHERE refresh_token LIKE 'encb:%')
		FROM (SELECT refresh_token FROM desktop_sessions UNION ALL SELECT refresh_token FROM desktop_sign_ins) kept WHERE refresh_token <> ''`).Scan(&tokens, &sealed); err != nil {
		t.Fatal(err)
	}
	if tokens == 0 || sealed != tokens {
		t.Errorf("%d of %d refresh tokens are encrypted", sealed, tokens)
	}
}

// dump3720 is every record of the database, its audit records among them.
func dump3720(t *testing.T) string {
	t.Helper()
	container := os.Getenv("ISSUE_2965_DB_CONTAINER")
	if container == "" {
		container = "acme-dev-postgres"
	}
	out, err := exec.Command("docker", "exec", container, "pg_dump", "-U", "platform", "--data-only", "--inserts", "mcp_platform").Output() // #nosec G204 -- the dev stack's own database
	if err != nil {
		t.Fatalf("copying the database: %v", err)
	}
	return string(out)
}

// A connection that signs in at an outside service is completed when the app
// opens that service in the browser, where nobody is signed in to the portal.
func TestIssue3720_AConnectionIsSignedInFromTheApp(t *testing.T) {
	s := newStack3720(t)
	ada := newPerson3720(t, "Ada", "dp_admin")
	app, _ := s.signedIn(desktoptest.NewClient(t), ada)
	idp := issue1759KeycloakBase() + "/realms/" + realm3720 + "/protocol/openid-connect"
	name := connect(t).connected("api", "acc3720", with(fixtureConnectionConfig("acc3720", ""), map[string]any{
		"auth_mode": "oauth", "oauth_grant": "authorization_code", "oauth_authorization_url": idp + "/auth", "oauth_token_url": idp + "/token",
		"oauth_client_id": "oauth-api-dev", "oauth_client_secret": "oauth-api-dev-secret", "oauth_scope": "openid",
	}))
	path := "/api/v1/admin/connections/api/" + name
	res := app.Ask(http.MethodPost, s.next()+path+"/oauth-start", map[string]any{"return_url": "/portal/admin/connections", "own_window": true}, "X-CSRF-Token", s.isIn(app, ada).CSRF)
	var started struct {
		URL string `json:"authorization_url"`
	}
	res.JSON(t, &started)

	browser := desktoptest.NewClient(t)
	page := browser.Ask(http.MethodGet, started.URL, nil)
	form := form3720.FindStringSubmatch(page.Body)
	if form == nil {
		t.Fatalf("the service does not ask who signs in: %d %.400s", page.Status, page.Body)
	}
	back := browser.Ask(http.MethodPost, html.UnescapeString(form[1]), url.Values{"username": {ada.email}, "password": {password3720}}.Encode(), "Content-Type", "application/x-www-form-urlencoded")
	at, err := url.Parse(back.Header.Get("Location"))
	if err != nil || at.Path != callback3249 {
		t.Fatalf("the service leads to %q", back.Header.Get("Location"))
	}
	end := browser.Ask(http.MethodGet, s.next()+at.RequestURI(), nil)
	if end.Status != http.StatusOK || !strings.Contains(end.Body, "You are signed in") || !strings.Contains(end.Body, name) {
		t.Errorf("the browser shows %d: %.900s", end.Status, end.Body)
	}
	var is struct {
		Acquired bool `json:"token_acquired"`
	}
	app.Ask(http.MethodGet, s.next()+path+"/oauth-status", nil).JSON(t, &is)
	if !is.Acquired {
		t.Error("the app does not see the connection signed in")
	}
}

// ---- in Chromium ----

func browser3720(t *testing.T, base, test string, who person3720, more ...string) {
	t.Helper()
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/desktop-app/playwright.config.ts", "--grep", test) // #nosec G204 -- a suite of this repository
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "DESKTOP_APP_BASE_URL="+base, "DESKTOP_APP_USER="+who.email, "DESKTOP_APP_PASSWORD="+password3720), more...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("in the browser: %v\n%s", err, out)
	}
}

// The setup page opens signed out, and its link carries the name the
// deployment has in its settings, also with spaces, "&" and letters that are
// not Latin.
func TestIssue3720_TheSetupLinkHasTheConfiguredName(t *testing.T) {
	const name = "Büro & 倉庫 100% #1"
	r := ownReplica(t, "3720", "named", "DEV_PORTAL_DESKTOP_NAME="+name)
	browser3720(t, r.base, "the setup page opens signed out", person3720{}, "DESKTOP_APP_NAME="+name)
}

// Turned off, the page says so, and no sign-in begins.
func TestIssue3720_TurnedOffNobodySignsIn(t *testing.T) {
	r := ownReplica(t, "3720", "off", "DEV_PORTAL_DESKTOP=false")
	browser3720(t, r.base, "the setup page says that the app is turned off", person3720{})
	res := desktoptest.NewClient(t).Ask(http.MethodGet, r.base+desktoptest.NewAttempt("laptop").Path(), nil)
	if res.Status != http.StatusFound || res.Header.Get("Location") != desktop.SetupPage {
		t.Errorf("a start is answered %d and leads to %q", res.Status, res.Header.Get("Location"))
	}
	for _, route := range []string{session3720, renew3720} {
		body := map[string]string{"code": "c", "verifier": "v", "credential": "a.b"}
		if route == renew3720 {
			body = map[string]string{"credential": "a.b"}
		}
		if res = desktoptest.App(t).Ask(http.MethodPost, r.base+route, body); res.Status != http.StatusUnauthorized {
			t.Errorf("%s is answered %d", route, res.Status)
		}
	}
}

// The question in the browser, answered by a person, opens the app.
func TestIssue3720_TheQuestionInTheBrowser(t *testing.T) {
	browser3720(t, newStack3720(t).public, "the browser asks before the app is signed in", newPerson3720(t, "Ana", "dp_analyst"))
}

// The portal in an ordinary browser asks for a sign-in when its session ended,
// as before. In the app it gets a new session first, and the page goes on.
func TestIssue3720_ThePortalWithAndWithoutTheApp(t *testing.T) {
	who := newPerson3720(t, "Ana", "dp_analyst")
	base := newStack3720(t).public
	browser3720(t, base, "an ordinary browser asks for a sign-in", who)
	browser3720(t, base, "the app renews the session", who)
}
