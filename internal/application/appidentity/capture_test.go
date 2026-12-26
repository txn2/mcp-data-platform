package appidentity

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const platformUser = "sub-pat"

var accountField = regexp.MustCompile(`name="account" value="([0-9a-f]+)"`)

// confirmAs sends method to the confirm page as user, with the session cookie
// given, and what its form posts.
func (h *harness) confirmAs(user string, cookie *http.Cookie, method, account string, headers map[string]string) (*httptest.ResponseRecorder, bool) {
	h.t.Helper()
	r := httptest.NewRequestWithContext(context.Background(), method, "https://"+host+PathCapture, strings.NewReader(url.Values{fieldAccount: {account}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	r.AddCookie(cookie)
	person, err := h.svc.Session(r, appID, envDev)
	require.NoError(h.t, err)
	w, forgot := httptest.NewRecorder(), false
	h.svc.ServeCapture(w, r, h.target(), PlatformUser{ID: user, Email: user + "@example.com", Forget: func() { forgot = true }}, person)
	return w, forgot
}

var fromThePage = map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "navigate"}

// TestCapture_AnAccountIsConfirmedFromItsPageByItsOwner holds #3006's link: a
// GET stores nothing, only the page's own form for the two accounts it named
// does, and the account is the one whose session the request carries.
func TestCapture_AnAccountIsConfirmedFromItsPageByItsOwner(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	cookie := h.signIn(person())

	shown, _ := h.confirmAs(platformUser, cookie, http.MethodGet, "", nil)
	require.Equal(t, http.StatusOK, shown.Code)
	assert.Contains(t, shown.Body.String(), "sub-pat@example.com")
	assert.Contains(t, shown.Header().Get("Content-Security-Policy"), "form-action 'self'")
	assert.NotContains(t, shown.Body.String(), cookie.Value, "the page holds no session")
	account := accountField.FindStringSubmatch(shown.Body.String())[1]
	read, _ := h.confirmAs(platformUser, cookie, http.MethodGet, "", map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors"})
	assert.Equal(t, http.StatusForbidden, read.Code)
	assert.NotContains(t, read.Body.String(), "sub-pat", "a script on the address reads nobody's platform account")
	_, err := h.svc.CapturePerson(ctx, platformUser, appID, envDev)
	require.ErrorIs(t, err, ErrNotConfirmed, "showing the page confirms nothing")

	for name, c := range map[string]struct {
		user, account string
		headers       map[string]string
		want          int
	}{
		"another site's page":      {platformUser, account, map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "navigate"}, http.StatusForbidden},
		"a script's fetch":         {platformUser, account, map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors"}, http.StatusForbidden},
		"another origin":           {platformUser, account, map[string]string{"Origin": "https://evil.example.com"}, http.StatusForbidden},
		"no origin":                {platformUser, account, nil, http.StatusForbidden},
		"a page shown for another": {"sub-other", account, fromThePage, http.StatusConflict},
		"no account named":         {platformUser, "", fromThePage, http.StatusConflict},
	} {
		w, forgot := h.confirmAs(c.user, cookie, http.MethodPost, c.account, c.headers)
		assert.Equal(t, c.want, w.Code, name)
		assert.False(t, forgot, name)
		assert.Empty(t, h.store.accounts, name)
	}
	w, _ := h.confirmAs(platformUser, cookie, http.MethodDelete, "", nil)
	assert.Equal(t, http.StatusMethodNotAllowed, w.Code)

	done, forgot := h.confirmAs(platformUser, cookie, http.MethodPost, account, fromThePage)
	require.Equal(t, http.StatusOK, done.Code)
	assert.Contains(t, done.Body.String(), "Screenshots now use this account")
	assert.True(t, forgot, "the platform sign-in is forgotten on the application's address")
	again, _ := h.confirmAs(platformUser, cookie, http.MethodGet, "", nil)
	assert.Contains(t, again.Body.String(), "Screenshots now use this account")

	got, err := h.svc.CapturePerson(ctx, platformUser, appID, envDev)
	require.NoError(t, err)
	assert.Equal(t, h.idp.srv.URL, got.Issuer)
	assert.NotEmpty(t, got.Subject)

	h.store.fail = errDown
	failed, forgot := h.confirmAs(platformUser, cookie, http.MethodPost, account, fromThePage)
	assert.Equal(t, http.StatusServiceUnavailable, failed.Code)
	assert.False(t, forgot)
}

// TestCapturePerson_NeedsTheConfirmedAccountSignedInNow: no one else's link,
// environment or account opens anything, and a session that ended closes it.
func TestCapturePerson_NeedsTheConfirmedAccountSignedInNow(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	cookie := h.signIn(person())
	shown, _ := h.confirmAs(platformUser, cookie, http.MethodGet, "", nil)
	h.confirmAs(platformUser, cookie, http.MethodPost, accountField.FindStringSubmatch(shown.Body.String())[1], fromThePage)

	var seen time.Time
	for _, s := range h.store.sessions {
		seen = s.LastSeenAt
	}
	h.now = h.now.Add(5 * time.Minute)
	_, err := h.svc.CapturePerson(ctx, platformUser, appID, envDev)
	require.NoError(t, err)
	for _, s := range h.store.sessions {
		assert.Equal(t, seen, s.LastSeenAt, "a capture does not keep the session going")
	}
	for _, c := range [][3]string{{"sub-other", appID, envDev}, {"", appID, envDev}, {platformUser, "app_2", envDev}, {platformUser, appID, "prod"}} {
		_, err := h.svc.CapturePerson(ctx, c[0], c[1], c[2])
		require.ErrorIs(t, err, ErrNotConfirmed)
	}

	a, err := h.svc.CaptureAccount(ctx, platformUser, appID, envDev)
	require.NoError(t, err)
	assert.True(t, a.SignedIn)

	other := *a
	other.Subject = "someone-else"
	h.store.accounts[platformUser+"/"+key(appID, envDev)] = other
	_, err = h.svc.CapturePerson(ctx, platformUser, appID, envDev)
	require.ErrorIs(t, err, ErrNoSession, "the same email under another subject is another account")
	h.store.accounts[platformUser+"/"+key(appID, envDev)] = *a

	_, err = h.store.EndSessions(ctx, appID, envDev, h.now)
	require.NoError(t, err)
	_, err = h.svc.CapturePerson(ctx, platformUser, appID, envDev)
	require.ErrorIs(t, err, ErrNoSession)
	a, err = h.svc.CaptureAccount(ctx, platformUser, appID, envDev)
	require.NoError(t, err)
	assert.False(t, a.SignedIn)

	removed, err := h.svc.RemoveCaptureAccount(ctx, platformUser, appID, envDev)
	require.NoError(t, err)
	assert.True(t, removed)
	_, err = h.svc.CaptureAccount(ctx, platformUser, appID, envDev)
	require.ErrorIs(t, err, ErrNotConfirmed)
	h.store.fail = errDown
	_, err = h.svc.CapturePerson(ctx, platformUser, appID, envDev)
	require.ErrorIs(t, err, errDown)
}

// TestWithCapture_NamesThePersonOnItsOwnEnvironmentAlone: the person rides
// the request's context, so no cookie is read or needed, and another
// application or environment reads nobody.
func TestWithCapture_NamesThePersonOnItsOwnEnvironmentAlone(t *testing.T) {
	h := newHarness(t)
	who := &Person{Issuer: "https://a", Subject: "u", Email: "e@example.com"}
	r := httptest.NewRequestWithContext(WithCapture(context.Background(), appID, envDev, who), http.MethodGet, "https://tile.invalid/endpoints/me", http.NoBody)
	got, err := h.svc.Session(r, appID, envDev)
	require.NoError(t, err)
	assert.Same(t, who, got)
	caller, err := EndpointIdentity{Service: h.svc}.Caller(r, appID, envDev, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"e@example.com", "https://a", "u"}, []string{caller.Email, caller.Issuer, caller.Subject})
	_, err = h.svc.Session(r, appID, "prod")
	require.ErrorIs(t, err, ErrNoSession)
	_, err = h.svc.Session(r, "app_2", envDev)
	require.ErrorIs(t, err, ErrNoSession)
}

func TestNameOf(t *testing.T) {
	assert.Equal(t, "e", nameOf(&Person{Email: "e", Name: "n", Subject: "s"}))
	assert.Equal(t, "n", nameOf(&Person{Name: "n", Subject: "s"}))
	assert.Equal(t, "s", nameOf(&Person{Subject: "s"}))
	assert.Equal(t, "not a url", hostOf("not a url"))
}

func TestPostgresStore_CaptureAccounts(t *testing.T) {
	s, mock := mockStore(t)
	ctx, q, now := context.Background(), regexp.QuoteMeta, time.Now()
	a := &CaptureAccount{UserID: "u", ApplicationID: "app_1", Environment: "dev", Issuer: "https://a", Subject: "s", Email: "e", Name: "n", ConfirmedAt: now}
	mock.ExpectExec(q("INSERT INTO application_capture_accounts")).WithArgs("u", "app_1", "dev", "https://a", "s", "e", "n", now).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.confirmCaptureAccount(ctx, a))
	mock.ExpectExec(q("INSERT INTO application_capture_accounts")).WillReturnError(errDown)
	require.ErrorIs(t, s.confirmCaptureAccount(ctx, a), errDown)

	cols := []string{"issuer", "subject", "email", "name", "confirmed_at"}
	mock.ExpectQuery(q("FROM application_capture_accounts")).WithArgs("u", "app_1", "dev").WillReturnRows(sqlmock.NewRows(cols).AddRow("https://a", "s", "e", "n", now))
	got, err := s.captureAccount(ctx, "u", "app_1", "dev")
	require.NoError(t, err)
	assert.Equal(t, a, got)
	mock.ExpectQuery(q("FROM application_capture_accounts")).WillReturnError(sql.ErrNoRows)
	_, err = s.captureAccount(ctx, "u", "app_1", "dev")
	require.ErrorIs(t, err, ErrNotConfirmed)
	mock.ExpectQuery(q("FROM application_capture_accounts")).WillReturnError(errDown)
	_, err = s.captureAccount(ctx, "u", "app_1", "dev")
	require.ErrorIs(t, err, errDown)

	mock.ExpectExec(q("DELETE FROM application_capture_accounts")).WithArgs("u", "app_1", "dev").WillReturnResult(sqlmock.NewResult(0, 1))
	ok, err := s.removeCaptureAccount(ctx, "u", "app_1", "dev")
	require.NoError(t, err)
	assert.True(t, ok)
	mock.ExpectExec(q("DELETE FROM application_capture_accounts")).WillReturnError(errDown)
	_, err = s.removeCaptureAccount(ctx, "u", "app_1", "dev")
	require.ErrorIs(t, err, errDown)

	account := &CaptureAccount{ApplicationID: "app_1", Environment: "dev", Issuer: "https://a", Subject: "s"}
	mock.ExpectQuery(q("issuer = $3 AND subject = $4")).WithArgs("app_1", "dev", "https://a", "s", now).WillReturnRows(sqlmock.NewRows(sessionCols).AddRow(sessionRow()...))
	se, err := s.sessionOf(ctx, account, now)
	require.NoError(t, err)
	assert.Equal(t, "e@x", se.person().Email)
	mock.ExpectQuery(q("issuer = $3 AND subject = $4")).WillReturnError(sql.ErrNoRows)
	_, err = s.sessionOf(ctx, account, now)
	require.ErrorIs(t, err, ErrNoSession)
	mock.ExpectQuery(q("issuer = $3 AND subject = $4")).WillReturnError(errDown)
	_, err = s.sessionOf(ctx, account, now)
	require.ErrorIs(t, err, errDown)
}
