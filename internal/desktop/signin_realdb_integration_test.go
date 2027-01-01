//go:build integration

package desktop

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/desktop/desktoptest"
	"github.com/txn2/mcp-data-platform/internal/desktop/idptest"
)

// Each step of a sign-in reaches another replica, and the app ends as the
// person who signed in. The browser's own session at the portal is the same
// before and after, also when somebody else signs in for the app.
func TestASignInOverTwoReplicas_RealDB(t *testing.T) {
	w := newWorld(t)
	browser, app := desktoptest.NewClient(t), desktoptest.App(t)
	require.Equal(t, "/portal/", browser.Follow(w.at(0, "/portal/auth/login"), nil))
	portal := browser.Cookie(w.at(0, "/portal/"), "mcp_session")
	require.NotEmpty(t, portal)
	require.Equal(t, "Ana@example.com analyst", w.me(0, browser))

	sam := &idptest.Person{Subject: "kc-sam", Email: "sam@example.com", First: "Sam", Roles: []string{"engineer"}}
	w.provider.Set(func(p *idptest.Settings) { p.Person = sam })
	attempt := desktoptest.NewAttempt("  SAM's\u202e Mac\x00Book  ")
	require.Equal(t, SignInPage, browser.Follow(w.at(0, attempt.Path()), w.turns()))
	q := w.question(browser)
	assert.Equal(t, "Sam", q.Name)
	assert.Equal(t, "sam@example.com", q.Email)
	assert.Equal(t, "SAM's Mac Book", q.Device)
	assert.Equal(t, attempt.State, mustQuery(t, q.Other).Get("state"))
	assert.Equal(t, "other", mustQuery(t, q.Other).Get("account"))

	res := browser.Ask(http.MethodPost, w.at(1, "/portal/auth/desktop/confirm"), answer{Token: q.Token}, "Origin", w.replicas[0].URL)
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	assert.Equal(t, "no-store", res.Header.Get("Cache-Control"))
	var opened Opened
	res.JSON(t, &opened)
	assert.Equal(t, 60, opened.Seconds)
	link, err := url.Parse(opened.Open)
	require.NoError(t, err)
	assert.Equal(t, "plexara", link.Scheme)
	assert.Equal(t, "auth", link.Host)
	assert.Equal(t, []string{"1", w.replicas[0].URL, attempt.State}, []string{link.Query().Get("v"), link.Query().Get("url"), link.Query().Get("state")})
	assert.Equal(t, stateOver, w.question(browser).State, "it was answered")

	res = app.Ask(http.MethodPost, w.at(1, "/portal/auth/desktop/session"), map[string]string{"code": link.Query().Get("code"), "verifier": attempt.Verifier})
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	credential := credentialOf(t, res)
	require.Len(t, res.Cookies, 1)
	assert.Equal(t, "mcp_session", res.Cookies[0].Name)
	assert.Equal(t, 900, res.Cookies[0].MaxAge)
	assert.True(t, res.Cookies[0].HttpOnly)
	for i := range w.replicas {
		assert.Equal(t, "sam@example.com engineer", w.me(i, app))
	}
	res = w.renew(0, app, credential)
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	assert.NotEqual(t, credential, credentialOf(t, res))
	assert.Equal(t, "sam@example.com engineer", w.me(1, app))

	assert.Equal(t, portal, browser.Cookie(w.at(0, "/portal/"), "mcp_session"))
	assert.Equal(t, "Ana@example.com analyst", w.me(1, browser))

	// Only the app asks for a refresh token that outlives the browser.
	asked := w.provider.Asked()
	require.Len(t, asked, 2)
	assert.NotContains(t, asked[0].Get("scope"), "offline_access")
	assert.Contains(t, asked[1].Get("scope"), "offline_access")
	assert.Empty(t, asked[1].Get("prompt"))
	assert.Equal(t, asked[0].Get("redirect_uri"), asked[1].Get("redirect_uri"), "the provider needs no new address")

	devices, err := w.replicas[0].svc.Devices(t.Context(), "sam@example.com")
	require.NoError(t, err)
	require.Len(t, devices, 1)
	assert.Equal(t, "SAM's Mac Book", devices[0].Name)
	assert.Equal(t, "macOS", devices[0].System)
	assert.Equal(t, []string{"sam@example.com engineer"}, w.replicas[1].seen, "the directory hears of a sign-in of the app")
}

func mustQuery(t *testing.T, address string) url.Values {
	t.Helper()
	u, err := url.Parse(address)
	require.NoError(t, err)
	require.Empty(t, u.Host, "it stays on the platform")
	return u.Query()
}

// A code works once, for sixty seconds, and with its own verifier. A wrong
// verifier uses it up.
func TestACodeWorksOnce_RealDB(t *testing.T) {
	w := newWorld(t)
	browser, app := desktoptest.NewClient(t), desktoptest.App(t)
	exchange := func(code, verifier string) desktoptest.Answer {
		return app.Ask(http.MethodPost, w.at(0, "/portal/auth/desktop/session"), map[string]string{"code": code, "verifier": verifier})
	}

	attempt := desktoptest.NewAttempt("laptop")
	code := w.code(browser, attempt)
	require.Equal(t, http.StatusOK, exchange(code, attempt.Verifier).Status)
	second := exchange(code, attempt.Verifier)
	assert.Equal(t, http.StatusUnauthorized, second.Status)
	assert.Empty(t, second.Cookies)

	attempt = desktoptest.NewAttempt("laptop")
	code = w.code(browser, attempt)
	assert.Equal(t, http.StatusUnauthorized, exchange(code, desktoptest.NewAttempt("").Verifier).Status)
	assert.Equal(t, http.StatusUnauthorized, exchange(code, attempt.Verifier).Status, "the wrong verifier used it up")

	attempt = desktoptest.NewAttempt("laptop")
	code = w.code(browser, attempt)
	w.clock.pass(61 * time.Second)
	assert.Equal(t, http.StatusUnauthorized, exchange(code, attempt.Verifier).Status)

	assert.Equal(t, 1, w.count(`SELECT count(*) FROM desktop_sessions`))
	assert.Zero(t, w.count(`SELECT count(*) FROM desktop_sign_ins`))
	for _, code := range []string{"", "nothing"} {
		assert.Equal(t, http.StatusUnauthorized, exchange(code, attempt.Verifier).Status)
	}
}

// What a sign-in may come to instead of a yes.
func TestASignInThatDoesNotEndInTheApp_RealDB(t *testing.T) {
	w := newWorld(t)
	browser := desktoptest.NewClient(t)
	attempt := desktoptest.NewAttempt("laptop")
	open := func(path string) Question {
		require.Equal(t, SignInPage, browser.Follow(w.at(0, path), nil))
		return w.question(browser)
	}
	assert.Equal(t, Question{State: stateOver}, w.question(browser), "nothing was begun")

	// The provider says no: the page has the code of the fault and the way to
	// try again, which works.
	w.provider.Set(func(p *idptest.Settings) { p.Refuses = "access_denied" })
	q := open(attempt.Path())
	assert.Equal(t, stateFailed, q.State)
	assert.Equal(t, "access_denied", q.Error)
	require.NotEmpty(t, q.Again)

	// The code cannot be exchanged.
	w.provider.Set(func(p *idptest.Settings) { p.Down = true })
	q = open(q.Again)
	assert.Equal(t, "auth_failed", q.Error)
	w.provider.Set(func(p *idptest.Settings) { p.Down = false })
	q = open(q.Again)
	require.Equal(t, stateAsk, q.State)

	// Another account: the provider is told to offer a choice.
	other := open(q.Other)
	require.Equal(t, stateAsk, other.State)
	asked := w.provider.Asked()
	assert.Equal(t, "select_account", asked[len(asked)-1].Get("prompt"))
	assert.NotEqual(t, q.Token, other.Token)

	// The token belongs to one sign-in, and another one's is worth nothing.
	press := func(path, token string, headers ...string) int {
		return browser.Ask(http.MethodPost, w.at(0, path), answer{Token: token}, headers...).Status
	}
	const confirm, cancel = "/portal/auth/desktop/confirm", "/portal/auth/desktop/cancel"
	assert.Equal(t, http.StatusGone, press(confirm, q.Token))
	assert.Equal(t, http.StatusGone, press(confirm, ""))
	assert.Equal(t, http.StatusForbidden, press(confirm, other.Token, "Origin", "https://elsewhere.example.com"))
	assert.Equal(t, http.StatusForbidden, press(confirm, other.Token, "Origin", "null"))
	assert.Equal(t, http.StatusUnsupportedMediaType, press(confirm, other.Token, "Content-Type", "text/plain"))
	stranger := desktoptest.NewClient(t)
	assert.Equal(t, http.StatusGone, stranger.Ask(http.MethodPost, w.at(0, confirm), answer{Token: other.Token}).Status, "a browser that is not in the middle of it")

	assert.Equal(t, http.StatusNoContent, press(cancel, other.Token))
	assert.Equal(t, stateOver, w.question(browser).State)
	assert.Equal(t, http.StatusGone, press(confirm, other.Token))

	// It ends with the time the app waits, also when it was begun again.
	attempt = desktoptest.NewAttempt("laptop")
	require.Equal(t, stateAsk, open(attempt.Path()).State)
	w.clock.pass(10 * time.Minute)
	again := open(attempt.Path())
	require.Equal(t, stateAsk, again.State)
	w.clock.pass(6 * time.Minute)
	assert.Equal(t, stateOver, w.question(browser).State)
	assert.Equal(t, http.StatusGone, press(confirm, again.Token))

	// An address the app cannot have made has no way to try again.
	for _, bad := range []string{"?state=short&code_challenge=x&device=d", "?device=d", strings.Replace(attempt.Path()[len("/portal/auth/desktop"):], "code_challenge", "challenge", 1)} {
		q = open("/portal/auth/desktop" + bad)
		assert.Equal(t, Question{State: stateFailed, Error: "invalid_request"}, q)
	}
	assert.Zero(t, w.count(`SELECT count(*) FROM desktop_sessions`))
}

// Neither sign-in can be finished with the answer to the other one, or in
// another browser.
func TestACallbackBelongsToItsSignIn_RealDB(t *testing.T) {
	w := newWorld(t)
	browser, stranger := desktoptest.NewClient(t), desktoptest.NewClient(t)
	start := browser.Ask(http.MethodGet, w.at(0, desktoptest.NewAttempt("laptop").Path()), nil)
	require.Equal(t, http.StatusFound, start.Status)
	back := browser.Ask(http.MethodGet, start.Header.Get("Location"), nil).Header.Get("Location")
	require.Contains(t, back, "state=desktop.")

	require.Equal(t, SignInPage, stranger.Follow(back, nil))
	assert.Equal(t, stateOver, w.question(stranger).State)
	assert.Zero(t, w.count(`SELECT count(*) FROM desktop_sign_ins`), "nothing is kept for a stranger")

	login := browser.Ask(http.MethodGet, w.at(0, "/portal/auth/login"), nil)
	portalBack := browser.Ask(http.MethodGet, login.Header.Get("Location"), nil).Header.Get("Location")
	u, err := url.Parse(portalBack)
	require.NoError(t, err)
	q := u.Query()
	q.Set("state", "desktop."+q.Get("state"))
	u.RawQuery = q.Encode()
	require.Equal(t, SignInPage, browser.Follow(u.String(), nil))
	assert.Empty(t, browser.Cookie(w.at(0, "/portal/"), "mcp_session"))

	require.Equal(t, SignInPage, browser.Follow(back, nil), "the answer of its own provider still finishes it")
	assert.Equal(t, stateAsk, w.question(browser).State)
	require.Equal(t, SignInPage, browser.Follow(back, nil), "a second time it changes nothing")
	assert.Equal(t, stateAsk, w.question(browser).State)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM desktop_sign_ins`))
}

// Without a refresh token the sign-in lasts as long as a browser's, whatever
// the reason, and the log says why once.
func TestASignInWithoutARefreshToken_RealDB(t *testing.T) {
	for name, arrange := range map[string]struct {
		cfg   func(*Config)
		world func(*world)
		why   string
	}{
		"no encryption key":                   {cfg: func(c *Config) { c.Seal = nil }, why: "no encryption key"},
		"a person without the role":           {world: func(w *world) { w.person.NoOffline = true }, why: "refused the offline_access scope with not_allowed"},
		"a client without the scope (Refuse)": {world: func(w *world) { w.provider.Set(func(p *idptest.Settings) { p.Refuses = "invalid_scope" }) }, why: "refused the offline_access scope with invalid_scope"},
	} {
		t.Run(name, func(t *testing.T) {
			var change []func(*Config)
			if arrange.cfg != nil {
				change = append(change, arrange.cfg)
			}
			w := newWorld(t, change...)
			if arrange.world != nil {
				arrange.world(w)
			}
			browser, app := desktoptest.NewClient(t), desktoptest.App(t)
			credential := w.signedIn(browser, app)
			assert.Equal(t, "Ana@example.com analyst", w.me(0, app))
			assert.Zero(t, w.count(`SELECT count(*) FROM desktop_sessions WHERE refresh_token <> ''`))
			w.signedIn(browser, desktoptest.App(t))
			assert.Equal(t, 1, strings.Count(w.logs.String(), arrange.why), "it is said once")

			w.clock.pass(7*time.Hour + 50*time.Minute)
			res := w.renew(0, app, credential)
			require.Equal(t, http.StatusOK, res.Status)
			assert.InDelta(t, 600, res.Cookies[0].MaxAge, 5, "the cookie ends with the session")
			w.clock.pass(11 * time.Minute)
			assert.Equal(t, http.StatusUnauthorized, w.renew(0, app, credentialOf(t, res)).Status)
			assert.Zero(t, w.provider.Refreshes())
		})
	}
}

// Turned off, the start leads to the page that says so, and nobody signs in or
// renews. What takes a sign-in away still works.
func TestTurnedOff_RealDB(t *testing.T) {
	on := newWorld(t)
	browser, app := desktoptest.NewClient(t), desktoptest.App(t)
	credential := on.signedIn(browser, app)
	require.NotEmpty(t, on.me(0, app))
	attempt := desktoptest.NewAttempt("laptop")
	code := on.code(browser, attempt)

	for _, r := range on.replicas {
		r.svc.cfg.Enabled = false
	}
	assert.Equal(t, SetupPage, browser.Follow(on.at(0, attempt.Path()), nil))
	assert.Equal(t, stateOver, on.question(browser).State)
	assert.Equal(t, http.StatusUnauthorized, app.Ask(http.MethodPost, on.at(0, "/portal/auth/desktop/session"), map[string]string{"code": code, "verifier": attempt.Verifier}).Status)
	assert.Equal(t, http.StatusUnauthorized, on.renew(0, app, credential).Status)
	assert.Empty(t, on.me(0, app))
	assert.Equal(t, http.StatusNoContent, app.Ask(http.MethodPost, on.at(0, "/portal/auth/desktop/end"), Credentials{credential}).Status)
	assert.Zero(t, on.count(`SELECT count(*) FROM desktop_sessions`))
}

// Another site can set no session, whatever kind of request a browser lets it
// send.
func TestAnotherSiteSetsNoSession_RealDB(t *testing.T) {
	w := newWorld(t)
	browser, app := desktoptest.NewClient(t), desktoptest.App(t)
	credential := w.signedIn(browser, app)
	victim := desktoptest.NewClient(t)
	for name, headers := range map[string][]string{
		"a form":                        {"Content-Type", "application/x-www-form-urlencoded", "Origin", "https://elsewhere.example.com"},
		"a form that sends JSON":        {"Content-Type", "text/plain", "Origin", "https://elsewhere.example.com"},
		"a script without the header":   {"Origin", "https://elsewhere.example.com"},
		"a script with the header":      {"Origin", "https://elsewhere.example.com", AppHeader, "1"},
		"a sandboxed frame":             {"Origin", "null", AppHeader, "1"},
		"this site without the header":  {"Origin", w.replicas[0].URL},
		"no origin, without the header": {},
		"no origin, as a form":          {"Content-Type", "application/x-www-form-urlencoded", AppHeader, "1"},
	} {
		for _, route := range []string{"session", "renew", "end"} {
			res := victim.Ask(http.MethodPost, w.at(0, "/portal/auth/desktop/"+route), Credentials{credential}, headers...)
			assert.Contains(t, []int{http.StatusForbidden, http.StatusUnsupportedMediaType}, res.Status, "%s: %s", name, route)
			assert.Empty(t, res.Cookies, "%s: %s", name, route)
		}
	}
	assert.Equal(t, http.StatusBadRequest, app.Ask(http.MethodPost, w.at(0, "/portal/auth/desktop/renew"), "{").Status)
	assert.Equal(t, http.StatusBadRequest, app.Ask(http.MethodPost, w.at(0, "/portal/auth/desktop/renew"), Credentials{strings.Repeat("a", maxBody)}).Status)
	assert.Equal(t, http.StatusNotFound, app.Ask(http.MethodGet, w.at(0, "/portal/auth/desktop/renew"), nil).Status, "it is no page")
	assert.Equal(t, http.StatusOK, w.renew(0, app, credential).Status, "none of it used the credential")
}
