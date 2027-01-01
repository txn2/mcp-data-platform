package browsersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ScopeOffline asks the identity provider for a refresh token that outlives
// the browser's session at the provider.
const ScopeOffline = "offline_access"

// Authorization is a sign-in to ask the identity provider for.
type Authorization struct {
	// State comes back with the answer. Verifier is what the code of the
	// answer is redeemed with.
	State, Verifier string
	// ChooseAccount asks the provider to offer a choice of accounts.
	ChooseAccount bool
	// Offline asks for ScopeOffline.
	Offline bool
}

// AuthorizationURL is the provider's address that begins a sign-in, which ends
// at the flow's redirect address.
func (f *Flow) AuthorizationURL(a Authorization) string {
	scopes := f.cfg.Scopes
	if a.Offline && !slices.Contains(scopes, ScopeOffline) {
		scopes = append(slices.Clone(scopes), ScopeOffline)
	}
	params := url.Values{
		"response_type":         {paramCode},
		paramClientID:           {f.cfg.ClientID},
		"redirect_uri":          {f.cfg.RedirectURI},
		"scope":                 {strings.Join(scopes, " ")},
		logKeyState:             {a.State},
		"code_challenge":        {pkceChallenge(a.Verifier)},
		"code_challenge_method": {codeChallengeS256},
	}
	if a.ChooseAccount {
		params.Set(paramPrompt, promptChoose)
		// A provider that offers no choice asks for the sign-in again instead.
		params.Set("max_age", "0")
	}
	return f.endpoints.AuthorizationEndpoint + "?" + params.Encode()
}

// MayOffline reports whether the provider may give ScopeOffline: it lists the
// scope, or lists none.
func (f *Flow) MayOffline() bool {
	return len(f.endpoints.ScopesSupported) == 0 || slices.Contains(f.endpoints.ScopesSupported, ScopeOffline)
}

// Grant is what the provider answers for a code or a refresh token.
type Grant struct {
	// Claims are the person, nil when a renewal brought no id_token.
	Claims *SessionClaims
	// RefreshToken is empty when the provider gave none, or no new one.
	RefreshToken string
}

// Redeem exchanges the code of a finished sign-in. It begins no session.
func (f *Flow) Redeem(ctx context.Context, code, verifier string) (*Grant, error) {
	tokens, err := f.exchangeCode(ctx, code, verifier)
	if err != nil {
		return nil, err
	}
	return f.grantOf(tokens)
}

// Renew asks the provider about a person again with their refresh token.
// Refused tells its refusal from a provider that could not be asked.
func (f *Flow) Renew(ctx context.Context, refreshToken string) (*Grant, error) {
	tokens, err := f.askTokens(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	})
	if err != nil {
		return nil, err
	}
	return f.grantOf(tokens)
}

func (f *Flow) grantOf(tokens *tokenResponse) (*Grant, error) {
	grant := &Grant{RefreshToken: tokens.RefreshToken}
	if tokens.IDToken == "" {
		return grant, nil
	}
	claims, err := f.parseIDToken(tokens.IDToken)
	if err != nil {
		return nil, err
	}
	grant.Claims = claims
	return grant, nil
}

// refusals are the errors with which a provider says that this person may not
// go on, or not without signing in again. Another error of the token endpoint
// (invalid_client, a 5xx) says nothing about the person.
var refusals = []string{
	"invalid_grant", "access_denied", "not_allowed", "login_required", "interaction_required",
	"consent_required", "account_selection_required",
}

// Refused reports whether err is the provider's refusal.
func Refused(err error) bool { return slices.Contains(refusals, ProviderCode(err)) }

// ProviderCode is the OAuth error the token endpoint refused a request with,
// empty for every other error.
func ProviderCode(err error) string {
	var te *tokenEndpointError
	if errors.As(err, &te) && te.status < http.StatusInternalServerError {
		return te.code
	}
	return ""
}

// oauthErrorCode is what an OAuth error code looks like. Anything else a
// provider puts there is not repeated.
var oauthErrorCode = regexp.MustCompile(`^[a-z_]{1,40}$`)

// askTokens posts form to the token endpoint as the platform's client.
func (f *Flow) askTokens(ctx context.Context, form url.Values) (*tokenResponse, error) {
	form.Set(paramClientID, f.cfg.ClientID)
	if f.cfg.ClientSecret != "" {
		form.Set("client_secret", f.cfg.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoints.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("creating token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := f.httpClient().Do(req) // #nosec G107 G704 -- URL from admin-controlled OIDC issuer config
	if err != nil {
		return nil, fmt.Errorf("token request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes))

	if resp.StatusCode != http.StatusOK {
		var said struct {
			Error string `json:"error"`
		}
		_ = body.Decode(&said) // an answer that is no JSON names no error
		if !oauthErrorCode.MatchString(said.Error) {
			said.Error = ""
		}
		return nil, &tokenEndpointError{status: resp.StatusCode, code: said.Error}
	}

	var tokens tokenResponse
	if err := body.Decode(&tokens); err != nil {
		return nil, fmt.Errorf("parsing token response: %w", err)
	}
	return &tokens, nil
}

// SignedIn records a completed sign-in: OnLogin and the hooks of AfterSignIn.
func (f *Flow) SignedIn(ctx context.Context, claims *SessionClaims) {
	f.Seen(claims)
	f.signedInMu.RLock()
	hooks := slices.Clone(f.signedIn)
	f.signedInMu.RUnlock()
	for _, fn := range hooks {
		fn(ctx, claims.Email)
	}
}

// Seen records in the known-users directory what the provider says about a
// person (#614). Nothing else sees a person who only has a session cookie,
// which never passes the token authenticator. It is best effort.
func (f *Flow) Seen(claims *SessionClaims) {
	if f.cfg.OnLogin != nil {
		f.cfg.OnLogin(claims.Email, claims.FirstName, claims.LastName, claims.UserID, claims.Roles, claims.EmailVerified)
	}
}

// SetSession puts a session of claims in the answer's cookie, for ttl. A
// session that would be over at once is refused.
func (f *Flow) SetSession(w http.ResponseWriter, claims SessionClaims, ttl time.Duration) error {
	if ttl < time.Second {
		return errors.New("the session has no time left")
	}
	cookie := f.cfg.Cookie
	cookie.TTL = ttl
	token, err := SignSession(claims, &cookie)
	if err != nil {
		return err
	}
	SetCookie(w, &cookie, token)
	return nil
}

// ClearSession removes the session cookie.
func (f *Flow) ClearSession(w http.ResponseWriter) { ClearCookie(w, &f.cfg.Cookie) }

// SessionTTL is how long a browser session lasts.
func (f *Flow) SessionTTL() time.Duration { return f.cfg.Cookie.effectiveTTL() }
