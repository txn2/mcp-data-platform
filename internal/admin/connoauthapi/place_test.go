package connoauthapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

// A sign-in ends for the address it was started for: one whose connection was
// moved is refused before the code is sent, and is not kept when the move came
// while the code was exchanged (#3470).
func TestASignInIsForTheAddressItWasStartedFor(t *testing.T) {
	var fx *oauthFixture
	exchanged, duringExchange := 0, func() {}
	srv := fakeIDPServer(t, func(w http.ResponseWriter, _ *http.Request) {
		exchanged++
		duringExchange()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"at","token_type":"Bearer","expires_in":3600}`)
	})
	fx = setupOAuthFixture(t, srv)
	key := connoauth.Key{Kind: connoauth.KindMCP, Name: "alpha"}
	at := func(api string) { fx.kind.parseCfg.SentTo = []string{api} }
	signIn := func(meanwhile func()) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		fx.handler.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/admin/connections/mcp/alpha/oauth-start", strings.NewReader(`{}`)))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		_, state, _ := strings.Cut(w.Body.String(), `"state":"`)
		state, _, _ = strings.Cut(state, `"`)
		meanwhile()
		w = httptest.NewRecorder()
		fx.handler.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/oauth/callback?code=c&state="+state, http.NoBody))
		return w
	}

	at("https://chat.example.com")
	moved := signIn(func() { at("https://chat.other.example") })
	assert.Equal(t, http.StatusBadRequest, moved.Code)
	assert.Contains(t, moved.Body.String(), "The settings were changed in the meantime")
	assert.Zero(t, exchanged, "the code is not sent")

	at("https://chat.example.com")
	duringExchange = func() { at("https://chat.other.example") }
	late := signIn(func() {})
	assert.Contains(t, late.Body.String(), "The settings were changed in the meantime")
	_, err := fx.store.Get(context.Background(), key)
	require.ErrorIs(t, err, connoauth.ErrTokenNotFound)
	assert.False(t, fx.kind.afterCalled)

	at("https://chat.example.com/v1")
	duringExchange = func() {}
	assert.Equal(t, http.StatusFound, signIn(func() { at("https://chat.example.com/v2") }).Code, "another path is the same place")
	row, err := fx.store.Get(context.Background(), key)
	require.NoError(t, err)
	assert.Equal(t, fx.kind.parseCfg.Place(), row.Place)
}
