//go:build integration

package desktop

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/desktop/desktoptest"
	"github.com/txn2/mcp-data-platform/internal/desktop/idptest"
)

// A removed computer is out at once where it was removed, within half a minute
// on the other replica, and cannot renew.
func TestARemovedComputerIsOut_RealDB(t *testing.T) {
	w := newWorld(t)
	app, other := desktoptest.App(t), desktoptest.App(t)
	credential := w.signedIn(desktoptest.NewClient(t), app)
	w.signedIn(desktoptest.NewClient(t), other)
	for i := range w.replicas {
		require.NotEmpty(t, w.me(i, app))
		require.NotEmpty(t, w.me(i, other))
	}
	devices, err := w.replicas[0].svc.Devices(t.Context(), "ana@example.com")
	require.NoError(t, err)
	require.Len(t, devices, 2)
	mine := devices[1]
	if x, err := w.replicas[0].svc.store.byFamily(t.Context(), hashed(strings.Split(credential, ".")[0])); assert.NoError(t, err) && x.ID != mine.ID {
		mine = devices[0]
	}
	_, err = w.replicas[0].svc.Remove(t.Context(), mine.ID, "sam@example.com")
	require.ErrorIs(t, err, ErrGone, "it is not Sam's")
	got, err := w.replicas[0].svc.Remove(t.Context(), mine.ID, "ana@example.com")
	require.NoError(t, err)
	assert.Equal(t, mine.ID, got.ID)

	assert.Empty(t, w.me(0, app))
	assert.NotEmpty(t, w.me(1, app), "the other replica asks the database every half minute")
	w.clock.pass(seenTime)
	assert.Empty(t, w.me(1, app))
	for i := range w.replicas {
		assert.NotEmpty(t, w.me(i, other), "the other computer stays")
	}
	assert.Equal(t, http.StatusUnauthorized, w.renew(1, app, credential).Status)
	_, err = w.replicas[1].svc.Remove(t.Context(), mine.ID, "ana@example.com")
	assert.ErrorIs(t, err, ErrGone)
}

// Signing out in the app ends that computer's session alone. The browser stays
// signed in at the portal, and the provider is not told.
func TestSigningOutInTheApp_RealDB(t *testing.T) {
	w := newWorld(t)
	browser, app, second := desktoptest.NewClient(t), desktoptest.App(t), desktoptest.App(t)
	require.Equal(t, "/portal/", browser.Follow(w.at(0, "/portal/auth/login"), nil))
	credential := w.signedIn(browser, app)
	later := w.signedIn(browser, second)

	res := app.Ask(http.MethodGet, w.at(0, "/portal/auth/logout"), nil)
	assert.Equal(t, http.StatusNoContent, res.Status)
	assert.Empty(t, res.Header.Get("Location"), "it leads to no provider")
	assert.Empty(t, app.Cookie(w.at(0, "/portal/"), "mcp_session"))
	assert.Equal(t, http.StatusUnauthorized, w.renew(0, app, credential).Status)
	assert.NotEmpty(t, w.me(0, browser))
	assert.NotEmpty(t, w.me(0, second))

	// With the cookie ended, the credential signs it out.
	second.Forget()
	res = second.Ask(http.MethodPost, w.at(1, "/portal/auth/desktop/end"), Credentials{later})
	assert.Equal(t, http.StatusNoContent, res.Status)
	assert.Empty(t, res.Body)
	assert.Zero(t, w.count(`SELECT count(*) FROM desktop_sessions`))
	for _, unknown := range []string{later, "", "a.b", "nothing"} {
		assert.Equal(t, http.StatusUnauthorized, second.Ask(http.MethodPost, w.at(1, "/portal/auth/desktop/end"), Credentials{unknown}).Status)
	}

	// The browser's own sign-out goes to the provider, as before.
	res = browser.Ask(http.MethodGet, w.at(0, "/portal/auth/logout"), nil)
	assert.Equal(t, http.StatusFound, res.Status)
	assert.Contains(t, res.Header.Get("Location"), "id_token_hint=")
}

// The database, and everything the platform logged, holds no secret of a
// sign-in.
func TestNoSecretIsKeptOrLogged_RealDB(t *testing.T) {
	w := newWorld(t)
	w.provider.Set(func(p *idptest.Settings) { p.Rotates = true })
	browser, app := desktoptest.NewClient(t), desktoptest.App(t)
	attempt := desktoptest.NewAttempt("laptop")
	code := w.code(browser, attempt)
	waiting := w.everyRow() // while the sign-in waits for the app
	secrets := []string{code, attempt.Verifier}
	exchange := func(verifier string) desktoptest.Answer {
		return app.Ask(http.MethodPost, w.at(0, "/portal/auth/desktop/session"), map[string]string{"code": code, "verifier": verifier})
	}
	res := exchange(attempt.Verifier)
	require.Equal(t, http.StatusOK, res.Status)
	credential := credentialOf(t, res)
	exchange(attempt.Verifier) // refused
	for range 3 {
		secrets = append(secrets, credential, strings.Split(credential, ".")[1], strings.Split(credential, ".")[0], app.Cookie(w.at(0, "/"), "mcp_session"))
		res = w.renew(0, app, credential)
		require.Equal(t, http.StatusOK, res.Status)
		credential = credentialOf(t, res)
	}
	kept := waiting + w.everyRow()
	w.provider.Set(func(p *idptest.Settings) { p.Down = true })
	w.renew(0, app, credential)
	w.renew(0, app, secrets[2]) // an old one
	kept += w.everyRow() + w.logs.String()
	secrets = append(secrets, w.provider.Secrets()...)
	require.Greater(t, len(secrets), 15)
	require.Contains(t, kept, "encb:", "the refresh token is there, encrypted")
	for _, secret := range secrets {
		require.NotEmpty(t, secret)
		assert.NotContains(t, kept, secret)
	}
}

// everyRow is both tables as text.
func (w *world) everyRow() string {
	w.t.Helper()
	var all strings.Builder
	for _, table := range []string{"desktop_sign_ins", "desktop_sessions"} {
		var text string
		require.NoError(w.t, w.db.QueryRowContext(w.t.Context(), `SELECT coalesce(string_agg(t::text, E'\n'), '') FROM `+table+` t`).Scan(&text))
		all.WriteString(text)
	}
	return all.String()
}

// A database that does not answer signs nobody out: the cookie is good for its
// time, and a renewal is to be tried again.
func TestADatabaseThatDoesNotAnswer_RealDB(t *testing.T) {
	w := newWorld(t)
	app := desktoptest.App(t)
	credential := w.signedIn(desktoptest.NewClient(t), app)
	require.NotEmpty(t, w.me(0, app))
	require.NoError(t, w.db.Close())
	w.clock.pass(seenTime)
	assert.NotEmpty(t, w.me(0, app))
	assert.NotEmpty(t, w.me(1, app))
	res := w.renew(0, app, credential)
	assert.Equal(t, http.StatusServiceUnavailable, res.Status)
	assert.NotContains(t, res.Body, "sql", "the answer does not repeat the error")
	assert.Equal(t, http.StatusServiceUnavailable, app.Ask(http.MethodGet, w.at(0, "/portal/auth/logout"), nil).Status)
}

// The person sees and removes their own computers, under any of their
// addresses, and an administrator anybody's, which is recorded.
func TestTheRoutesOfComputers_RealDB(t *testing.T) {
	w := newWorld(t)
	w.signedIn(desktoptest.NewClient(t), desktoptest.App(t))
	record := &recorded{}
	api := API{
		Service: w.replicas[0].svc, Trail: adminchange.Trail{Audit: record},
		Me:    func(r *http.Request) (email, id string) { return r.Header.Get("X-Who"), "" },
		Admin: func(*http.Request) string { return "admin@example.com" },
		Addresses: func(email string) []string {
			if email == "ana.silva@example.com" {
				return []string{email, "ana@example.com"}
			}
			return []string{email}
		},
	}
	open := func(h http.Handler) http.Handler { return h }
	mux := http.NewServeMux()
	api.Register(mux, open, open)
	ask := func(who, method, path string) (int, string) {
		r := httptest.NewRequest(method, path, http.NoBody)
		r.Header.Set("X-Who", who)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec.Code, rec.Body.String()
	}
	const mine, theirs = "/api/v1/portal/desktop/devices", "/api/v1/admin/people/Ana%40example.com/devices"
	code, _ := ask("", http.MethodGet, mine)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, body := ask("sam@example.com", http.MethodGet, mine)
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"devices":[]}`, body)

	code, body = ask("ANA.Silva@example.com", http.MethodGet, mine)
	require.Equal(t, http.StatusOK, code)
	var list struct{ Devices []map[string]any }
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	require.Len(t, list.Devices, 1)
	keys := make([]string, 0, 5)
	for k := range list.Devices[0] {
		keys = append(keys, k)
	}
	assert.ElementsMatch(t, []string{"id", "name", "system", "signed_in_at", "last_used_at"}, keys)
	id := list.Devices[0]["id"].(string)
	_, asAdmin := ask("", http.MethodGet, theirs)
	assert.JSONEq(t, body, asAdmin)

	code, _ = ask("sam@example.com", http.MethodDelete, mine+"/"+id)
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = ask("", http.MethodDelete, theirs+"/"+id)
	assert.Equal(t, http.StatusNoContent, code)
	code, _ = ask("", http.MethodDelete, theirs+"/"+id)
	assert.Equal(t, http.StatusNotFound, code)
	require.Len(t, record.events, 2)
	assert.Equal(t, "people.device_remove", record.events[0].ToolName)
	assert.Equal(t, map[string]any{"person": "ana@example.com", "device_id": id, "device": "anas-laptop", "system": "macOS"}, record.events[0].Parameters)
	assert.True(t, record.events[0].Success)
	assert.False(t, record.events[1].Success)

	w.signedIn(desktoptest.NewClient(t), desktoptest.App(t))
	devices, err := w.replicas[0].svc.Devices(t.Context(), "ana@example.com")
	require.NoError(t, err)
	code, _ = ask("ana@example.com", http.MethodDelete, mine+"/"+devices[0].ID)
	assert.Equal(t, http.StatusNoContent, code)

	require.NoError(t, w.db.Close())
	code, _ = ask("ana@example.com", http.MethodGet, mine)
	assert.Equal(t, http.StatusServiceUnavailable, code)
	code, _ = ask("ana@example.com", http.MethodDelete, mine+"/x")
	assert.Equal(t, http.StatusServiceUnavailable, code)
}

// What is known of a computer is forgotten when its last cookie has ended.
func TestComputersAreForgotten_RealDB(t *testing.T) {
	w := newWorld(t)
	app := desktoptest.App(t)
	w.signedIn(desktoptest.NewClient(t), app)
	require.NotEmpty(t, w.me(0, app))
	seen := &w.replicas[0].svc.seen
	require.Len(t, seen.known, 1)
	w.clock.pass(2*cookieTime + time.Second)
	seen.of("another", w.clock.now())
	assert.Len(t, seen.known, 1)
	assert.Contains(t, seen.known, "another")
}
