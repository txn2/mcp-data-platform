package sitegw

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/site/sitecards"
)

const htmlFirst = "text/html,*/*;q=0.8"

// open is a browser opening target in a window.
func (ph *pageHarness) open(target string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+hostShop+target, http.NoBody)
	req.Header.Set("Accept", htmlFirst)
	rec := httptest.NewRecorder()
	ph.handler.ServeHTTP(rec, req)
	return rec
}

func (ph *pageHarness) openHandoff(q url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, portalURL+HandoffPath+"?"+q.Encode(), http.NoBody)
	req.Header.Set("Accept", htmlFirst)
	rec := httptest.NewRecorder()
	ph.pages.Handoff(rec, req)
	return rec
}

// TestAppDoors_ABrowserGetsAPage holds #3537 for an application's address: a
// window is told what is wrong in a sentence, under the application's name.
func TestAppDoors_ABrowserGetsAPage(t *testing.T) {
	ph := newPageHarness()
	unfinished := ph.open("/_auth?path=%2Fcart")
	assert.Equal(t, http.StatusBadRequest, unfinished.Code)
	assert.Contains(t, unfinished.Body.String(), "Open the page once more")
	assert.Contains(t, unfinished.Body.String(), `href="/cart"`)
	assert.Contains(t, unfinished.Body.String(), appShop)
	assert.Contains(t, ph.open("/_static/nope.css").Body.String(), "This page does not exist")

	bad := ph.openHandoff(handoffQuery(appShop, "evil.example", "/", stateValue))
	assert.Equal(t, http.StatusBadRequest, bad.Code)
	assert.Contains(t, bad.Body.String(), "This link does not work")
	assert.NotContains(t, bad.Body.String(), "evil.example", "anyone can write an address into a link")

	ph.caller, ph.authErr = nil, ephttp.PersonRefusedError{Email: "sam@example.com", Why: "an external persona reaches no endpoint"}
	denied := ph.openHandoff(handoffQuery(appShop, hostShop, "/cart", stateValue))
	assert.Equal(t, http.StatusForbidden, denied.Code)
	assert.Contains(t, denied.Body.String(), "sam@example.com")
	assert.Contains(t, denied.Body.String(), "account=other")
	assert.NotContains(t, denied.Body.String(), "external persona")

	ph.pages.PortalURL = ""
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+hostShop+"/", http.NoBody)
	req.Header.Set("Accept", htmlFirst)
	ph.pages.signIn(rec, req, appShop, signInAsk{target: "/"})
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), "Nobody can sign in here")
}

// TestAppDoors_AnotherAccount: the button starts a new sign-in here, and the
// portal's leg asks who signs in once, coming back to the same handoff.
func TestAppDoors_AnotherAccount(t *testing.T) {
	ph := newPageHarness()
	rec := ph.open(otherAccountPath("/cart?a=1"))
	require.Equal(t, http.StatusFound, rec.Code)
	loc, err := url.Parse(rec.Header().Get(headerLoc))
	require.NoError(t, err)
	assert.Equal(t, "/cart?a=1", loc.Query().Get(queryPath))
	require.Equal(t, sitecards.OtherAccount, loc.Query().Get(sitecards.AccountParam))
	cookieNamed(t, rec, cookieState)

	asked := ph.handoff(loc.Query())
	require.Equal(t, http.StatusFound, asked.Code)
	again := loc.Query()
	again.Del(sitecards.AccountParam)
	assert.Equal(t, epform.LoginAs(HandoffPath+"?"+again.Encode(), true), asked.Header().Get(headerLoc))

	assert.Equal(t, http.StatusBadRequest, ph.open("/_auth?account=other&path=%2F%2Fevil.example").Code, "never to another host")
}

// TestRefusePage: what an endpoint's own refusal becomes in a window, and what
// stays the JSON a program reads.
func TestRefusePage(t *testing.T) {
	ph := newPageHarness()
	ph.open("/")
	route := ph.server.routes[0]
	require.NotNil(t, route.Refuse)
	refuse := func(target, accept string, status int, why error) (bool, string) {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+hostShop+target, http.NoBody)
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		return route.Refuse(w, r, status, why), w.Body.String()
	}
	secret := errors.New("sql: secret detail")
	for status, want := range map[int]string{
		http.StatusNotFound: "This page does not exist", http.StatusForbidden: "You cannot use this application",
		http.StatusTooManyRequests: "very busy", http.StatusInternalServerError: "This application cannot be opened just now",
	} {
		done, body := refuse("/cart", htmlFirst, status, secret)
		assert.True(t, done, status)
		assert.Contains(t, body, want)
		assert.NotContains(t, body, "secret detail")
		done, body = refuse("/cart", "application/json", status, secret)
		assert.False(t, done, status)
		assert.Empty(t, body)
		done, _ = refuse("/endpoints/orders", htmlFirst, status, secret)
		assert.False(t, done, "an API path answers as it did")
	}
	_, body := refuse("/", htmlFirst, http.StatusServiceUnavailable, errors.Join(ephttp.ErrNoApplicationIdentity, secret))
	assert.Contains(t, body, "Signing in to "+appShop+" is not set up.")
	done, _ := refuse("/", htmlFirst, http.StatusMethodNotAllowed, secret)
	assert.False(t, done)
}
