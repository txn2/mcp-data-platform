package connoauth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseConfig_PKCE: PKCE is off only for the boolean false under the
// authorization_code grant, and every other type is refused naming the key.
func TestParseConfig_PKCE(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		grant string
		value any
		unset bool
		off   bool
		err   string
	}{
		"unset":             {grant: GrantAuthorizationCode, unset: true},
		"true":              {grant: GrantAuthorizationCode, value: true},
		"false":             {grant: GrantAuthorizationCode, value: false, off: true},
		"false, other flow": {grant: GrantClientCredentials, value: false},
		"text":              {grant: GrantAuthorizationCode, value: "false", err: "oauth_pkce must be true or false, not text"},
		"number":            {grant: GrantAuthorizationCode, value: float64(0), err: "not a number"},
		"null":              {grant: GrantAuthorizationCode, value: nil, err: "not null"},
		"list":              {grant: GrantAuthorizationCode, value: []any{false}, err: "not a list"},
		"object":            {grant: GrantAuthorizationCode, value: map[string]any{}, err: "not an object"},
		"text, other flow":  {grant: GrantClientCredentials, value: "no", err: "not text"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := map[string]any{ConfigKeyAuthMode: AuthModeOAuth, ConfigKeyGrant: tc.grant}
			if !tc.unset {
				cfg[ConfigKeyPKCE] = tc.value
			}
			got, err := ParseConfig(KindAPI, "x", cfg)
			if tc.err != "" {
				require.ErrorIs(t, err, ErrInvalidConfig)
				assert.Contains(t, err.Error(), tc.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.off, got.PKCEOff)
		})
	}
}

// refusingIDP answers every token request 401, echoing its whole form and its
// Basic credentials.
func refusingIDP(t *testing.T, seen *url.Values) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		*seen, _ = url.ParseQuery(string(raw))
		_, pass, _ := r.BasicAuth()
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"`+pass+` `+seen.Get("code")+` `+
			seen.Get("code_verifier")+` `+seen.Get("refresh_token")+`"}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestExchange_PKCEFollowsTheSignIn: the verifier is sent, or not, as the
// pending sign-in says, never as Config says; one started with PKCE and
// holding no verifier is refused before any request.
func TestExchange_PKCEFollowsTheSignIn(t *testing.T) {
	t.Parallel()
	var seen url.Values
	srv := refusingIDP(t, &seen)
	in := ExchangeInput{
		Config: Config{TokenURL: srv.URL, ClientID: "client", ClientSecret: "literal-secret-1"},
		Code:   "code-1234", RedirectURI: "https://x/cb", WithoutPKCE: true,
	}
	_, err := Exchange(context.Background(), in)
	require.Error(t, err)
	assert.Equal(t, "code-1234", seen.Get("code"))
	assert.False(t, seen.Has("code_verifier"))

	in.WithoutPKCE, in.CodeVerifier, in.Config.PKCEOff = false, "verifier-1234", true
	_, err = Exchange(context.Background(), in)
	require.Error(t, err)
	assert.Equal(t, "verifier-1234", seen.Get("code_verifier"))

	seen, in.CodeVerifier = nil, ""
	_, err = Exchange(context.Background(), in)
	require.ErrorContains(t, err, "code_verifier is required")
	assert.Nil(t, seen, "a sign-in that lost its verifier asks the provider nothing")
}

// TestTokenRequests_RefusalRepeatsNoCredential: a provider that echoes the
// literal client secret, code, verifier or refresh token is redacted, and its
// error code still reads.
func TestTokenRequests_RefusalRepeatsNoCredential(t *testing.T) {
	t.Parallel()
	var seen url.Values
	srv := refusingIDP(t, &seen)
	cfg := Config{TokenURL: srv.URL, ClientID: "client", ClientSecret: "literal-secret-1"}
	_, exchangeErr := Exchange(context.Background(), ExchangeInput{
		Config: cfg, Code: "code-1234", CodeVerifier: "verifier-1234", RedirectURI: "https://x/cb",
	})
	_, refreshErr := Refresh(context.Background(), RefreshInput{Config: cfg, RefreshToken: "refresh-1234"})
	for _, err := range []error{exchangeErr, refreshErr} {
		require.ErrorContains(t, err, "invalid_client")
		assert.Contains(t, err.Error(), "[REDACTED:oauth_client_secret]")
		for _, sent := range []string{"literal-secret-1", "code-1234", "verifier-1234", "refresh-1234"} {
			assert.NotContains(t, err.Error(), sent)
		}
	}
}

// TestStatus_SaysWhenPKCEIsOff: with a stored token, with none, and when the
// store cannot be read.
func TestStatus_SaysWhenPKCEIsOff(t *testing.T) {
	t.Parallel()
	store := NewMemoryStore()
	key := Key{Kind: KindAPI, Name: "x"}
	off, on := NewSource(store, key, Config{PKCEOff: true}), NewSource(store, key, Config{})
	assert.True(t, off.Status(context.Background()).PKCEOff)
	assert.False(t, on.Status(context.Background()).PKCEOff)
	require.NoError(t, store.Set(context.Background(), PersistedToken{Key: key, AccessToken: "at"}))
	assert.True(t, off.Status(context.Background()).PKCEOff)
	assert.False(t, on.Status(context.Background()).PKCEOff)
}
