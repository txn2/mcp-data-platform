//go:build integration

package connoauthapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/connsignin"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/authevents"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/pkcestore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// signInHarness drives a sign-in from its start to the page it ends on.
type signInHarness struct {
	t      *testing.T
	mux    *seamMux
	conns  *mockConnectionStore
	events *authevents.MemoryStore
	signs  *connsignin.Store
	answer http.HandlerFunc
}

func newSignInHarness(t *testing.T) *signInHarness {
	h := &signInHarness{t: t, events: authevents.NewMemoryStore(), signs: &connsignin.Store{DB: testdb.New(t)}}
	srv := fakeIDPServer(t, func(w http.ResponseWriter, r *http.Request) { h.answer(w, r) })
	h.answer = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"at-hush","token_type":"Bearer","expires_in":3600}`))
	}
	h.conns = &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "mcp", Name: "alpha", Config: map[string]any{"auth_mode": "oauth"}}}
	kind := &fakeOAuthKindHandler{parseCfg: connoauth.Config{
		AuthorizationURL: "https://login.example.com/authorize", TokenURL: srv.URL + "/token", ClientID: "cid", ClientSecret: "secret-hush",
	}}
	h.mux = testMux(Config{
		Connections: h.conns, Tokens: connoauth.NewMemoryStore(), Kinds: OAuthKindHandlers{"mcp": kind}, PKCEStore: pkcestore.NewMemoryStore(),
		AuthEvents: authevents.NewWriter(h.events, slog.Default()), AuthEventStore: h.events, SignIns: h.signs, Author: func(context.Context) string { return "ana@example.com" },
	})
	return h
}

func (h *signInHarness) start(body string) (int, string) {
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/admin/connections/mcp/alpha/oauth-start", strings.NewReader(body)))
	var out startConnectionOAuthResponse
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.State
}

func (h *signInHarness) back(query string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/oauth/callback?"+query, http.NoBody))
	assert.NotContains(h.t, w.Body.String(), "hush")
	return w
}

func TestEachEndOfASignInSaysWhatHappened_RealDB(t *testing.T) {
	h := newSignInHarness(t)
	_, state := h.start(`{"return_url":"/portal/admin/connections/mcp/alpha?tab=signin"}`)
	code := "code=c&state=" + url.QueryEscape(state)
	w := h.back(code)
	require.Equal(t, http.StatusFound, w.Code, w.Body.String())
	assert.Equal(t, "/portal/admin/connections/mcp/alpha?signed_in=1&tab=signin", w.Header().Get("Location"))
	w = h.back(code)
	assert.Contains(t, w.Body.String(), "This sign-in is no longer valid")
	assert.NotContains(t, w.Body.String(), "alpha")

	_, state = h.start(`{"own_window":true}`)
	w = h.back("code=c&state=" + url.QueryEscape(state))
	require.Equal(t, http.StatusOK, w.Code)
	for _, said := range []string{"You are signed in", "alpha", "login.example.com", "ana@example.com", "The sign-in cannot be renewed automatically. Someone has to sign in again after that."} {
		assert.Contains(t, w.Body.String(), said)
	}

	// Cancelled there: what the service said, bounded and as text, and one more try.
	_, state = h.start(`{"return_url":"/portal/here"}`)
	w = h.back("error=access_denied&error_description=" + url.QueryEscape("<b>no</b>"+strings.Repeat("x", 3000)) + "&state=" + url.QueryEscape(state))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "Sign-in was not completed")
	assert.Contains(t, w.Body.String(), "&lt;b&gt;no")
	assert.NotContains(t, w.Body.String(), strings.Repeat("x", 2001))
	assert.Contains(t, w.Body.String(), "sign_in_again="+url.QueryEscape(state))
	events, err := h.events.List(context.Background(), authevents.Filter{Kind: "mcp", Name: "alpha", Limit: 1})
	require.NoError(t, err)
	assert.Equal(t, authevents.TypeConnectCanceled, events[0].Type)
	assert.JSONEq(t, `{"reason":"refused","idp_error_code":"access_denied"}`, string(events[0].Detail))

	status, second := h.start(`{"again":"` + state + `"}`)
	require.Equal(t, http.StatusOK, status)
	w = h.back("code=c&state=" + url.QueryEscape(second))
	assert.Equal(t, "/portal/here?signed_in=1", w.Header().Get("Location"), "it goes back to where the first one was started")
	status, _ = h.start(`{"again":"` + state + `"}`)
	assert.Equal(t, http.StatusConflict, status, "once")
	status, _ = h.start(`{"again":"made-up"}`)
	assert.Equal(t, http.StatusConflict, status)
}

func TestWhyAnExchangeFailed_RealDB(t *testing.T) {
	h := newSignInHarness(t)
	refuse := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); _, _ = w.Write([]byte(body)) }
	}
	for heading, answer := range map[string]http.HandlerFunc{
		"The client ID or secret was rejected": refuse(http.StatusUnauthorized, `{"error":"invalid_client","error_description":"secret-hush is wrong"}`),
		"The sign-in failed":                   refuse(http.StatusBadRequest, `{"error":"invalid_scope"}`),
		"The service did not respond":          func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
	} {
		h.answer = answer
		_, state := h.start("")
		w := h.back("code=c&state=" + url.QueryEscape(state))
		assert.Contains(t, w.Body.String(), heading)
		assert.Contains(t, w.Body.String(), "The connection has not been changed.")
	}
	_, state := h.start("")
	assert.Contains(t, h.back("state="+url.QueryEscape(state)).Body.String(), "The response was incomplete")

	_, state = h.start("")
	h.conns.getErr = platform.ErrConnectionNotFound
	assert.Contains(t, h.back("code=c&state="+url.QueryEscape(state)).Body.String(), "The connection no longer exists")
	h.conns.getErr = nil

	// One that came back late is named by the code it brings.
	require.NoError(t, h.signs.Begin(context.Background(), "late", connsignin.Started{Kind: "mcp", Name: "alpha", Service: "login.example.com"}))
	_, err := h.signs.DB.Exec(`UPDATE connection_sign_ins SET started_at = NOW() - INTERVAL '11 minutes'`)
	require.NoError(t, err)
	w := h.back("code=c&state=late")
	assert.Contains(t, w.Body.String(), "The sign-in has expired")
	assert.Contains(t, w.Body.String(), "alpha")
}
