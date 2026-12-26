package appidentity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

// window is a browser opening path in a window.
func window(path string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+path, http.NoBody)
	r.Header.Set("Accept", "text/html,*/*;q=0.8")
	r.Header.Set("Sec-Fetch-Dest", "document")
	return r
}

func (h *harness) serve(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.svc.Serve(w, r, h.target())
	return w
}

// TestStart_AnotherAccount: only a person who asked for another account is
// asked at the provider which one to use (#3536).
func TestStart_AnotherAccount(t *testing.T) {
	h := newHarness(t)
	for path, want := range map[string]string{startAgain("/a", true): "select_account", StartURL("/a"): "", StartURL("/a") + "&account=x": ""} {
		to, err := url.Parse(h.serve(window(path)).Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, want, to.Query().Get("prompt"), path)
	}
}

// TestNotSignedIn_TheLineToCopy: a fault the person cannot settle comes with a
// code and the time in the deployment's zone, and says whom to tell.
func TestNotSignedIn_TheLineToCopy(t *testing.T) {
	h := newHarness(t)
	zone, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	h.now = time.Date(2026, 12, 22, 22, 10, 0, 0, time.UTC)
	h.svc.From.Zone = zone
	h.svc.Secrets = fakeSecrets{}
	q, binder := h.start("/orders")
	w := h.callback(q, binder)
	assert.Contains(t, w.Body.String(), "partner, December 22, 4:10 PM CST, SIGNIN-14")
	assert.Contains(t, w.Body.String(), "Send this information to the person who gave you the address:")
	assert.NotContains(t, w.Body.String(), "Try again", "trying again does not help")
	h.svc.From.Brand.Help = "help@example.com"
	q, binder = h.start("/orders")
	assert.Contains(t, h.callback(q, binder).Body.String(), "Write to help@example.com and include this information:")

	h.store.fail = errDown
	w = h.serve(window(StartURL("/orders")))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "If the problem continues, write to help@example.com and include this information:")
	assert.Contains(t, w.Body.String(), "SIGNIN-20")
	assert.Contains(t, w.Body.String(), "return_to=%2Forders", "trying again comes back to the page they wanted")
	assert.NotContains(t, w.Body.String(), errDown.Error())
}

// TestSignedOut_TheProvidersOwn: a provider that names its sign-out page is
// linked there, by the client it knows, and one that names none is not.
func TestSignedOut_TheProvidersOwn(t *testing.T) {
	h := newHarness(t)
	h.idp.signOut = "https://idp.example.com/logout?ui=1"
	w := h.serve(window(PathSignOut))
	assert.Contains(t, w.Body.String(), `href="https://idp.example.com/logout?client_id=partner-dev&amp;ui=1"`)
	assert.Contains(t, w.Body.String(), "You have signed out of partner.")
	for _, none := range []string{"", "javascript:alert(1)", "/logout"} {
		h = newHarness(t)
		h.idp.signOut = none
		w = h.serve(window(PathSignOut))
		assert.NotContains(t, w.Body.String(), "Sign out there", none)
		assert.Contains(t, w.Body.String(), "close the browser as well", none)
	}
}

// TestText_AProgramGetsWhatItGot: only a browser's window is answered a page
// where these addresses answered a line of text.
func TestText_AProgramGetsWhatItGot(t *testing.T) {
	h := newHarness(t)
	for name, c := range map[string]struct {
		serve  func(w http.ResponseWriter, r *http.Request)
		status int
		plain  string
		page   string
	}{
		"nothing there": {func(w http.ResponseWriter, r *http.Request) { h.svc.Serve(w, r, h.target()) }, http.StatusNotFound, "404 page not found\n", "Page not found"},
		"ended": {
			func(w http.ResponseWriter, r *http.Request) { h.svc.Ended(w, r, h.target()) }, http.StatusUnauthorized,
			"your sign-in has ended; open this page again\n", "Your session has expired. Sign in to return to this page.",
		},
		"not stored": {
			func(w http.ResponseWriter, r *http.Request) { h.svc.notStored(w, r, h.target(), errDown) }, http.StatusServiceUnavailable,
			"the account could not be confirmed; try again in a moment\n", "Your choice could not be saved",
		},
		"not started": {
			func(w http.ResponseWriter, r *http.Request) {
				h.svc.oursOr(w, r, h.target(), &trouble{kind: ours, said: "the sign-in could not be started", returnTo: "/"}, errDown)
			}, http.StatusServiceUnavailable, "the sign-in could not be started\n", "Something went wrong on our side.",
		},
	} {
		w := httptest.NewRecorder()
		c.serve(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+"/_auth/app/other", http.NoBody))
		assert.Equal(t, c.status, w.Code, name)
		assert.Equal(t, c.plain, w.Body.String(), name)
		w = httptest.NewRecorder()
		c.serve(w, window("/_auth/app/other"))
		assert.Equal(t, c.status, w.Code, name)
		assert.Contains(t, w.Body.String(), c.page, name)
		assert.NotContains(t, w.Body.String(), "sql: "+errDown.Error(), name)
	}
}

// TestCapturePage_LeadsBack to the site's page in the portal, and nowhere
// where the portal has no address of its own.
func TestCapturePage_LeadsBack(t *testing.T) {
	h := newHarness(t)
	tg := h.target()
	tg.SiteID = "site_1"
	draw := func(v captureView) string {
		w := httptest.NewRecorder()
		v.Target = tg
		h.svc.capturePage(w, http.StatusOK, v)
		assert.Equal(t, "same-origin", w.Header().Get("Cross-Origin-Opener-Policy"))
		return w.Body.String()
	}
	assert.NotContains(t, draw(captureView{}), "Not now")
	h.svc.From = pageframe.Deployment{Portal: "https://data.example.com/portal/", Brand: pageframe.Brand{Name: "Harbor Stores"}}
	assert.Contains(t, draw(captureView{}), `href="https://data.example.com/portal/sites/site_1">Not now`)
	assert.Contains(t, draw(captureView{Changed: true}), "has changed since you opened this page. Your choice was not saved.")
	done := draw(captureView{Confirmed: true})
	assert.Contains(t, done, `>Back to Harbor Stores</a>`)
	assert.NotContains(t, done, "<form")
}
