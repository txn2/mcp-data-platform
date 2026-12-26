package platform

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/platform/browserauth"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/observability/proxy"
)

// errNoToken simulates token authentication failing, proving the decision
// in the browser-session case comes from the pre-authenticated cookie user
// rather than the token authenticator.
var errNoToken = errors.New("no token")

// stubAuthorizer is a minimal middleware.Authorizer for the proxy
// authorization tests.
type stubAuthorizer struct {
	allowed bool
	persona string
}

func (s stubAuthorizer) IsAuthorized(_ context.Context, _ string, _ []string, _, _ string) (authorized bool, personaName, reason string) {
	return s.allowed, s.persona, ""
}

// TestObservabilityAuthorizer_HonorsBrowserSessionUser is the regression
// guard for the v1.69.0 bug where the portal's API Gateway and Health tabs
// (which call /api/v1/observability/*) bounced cookie-authenticated admins
// to the login page: the proxy authorizer only read header tokens, so a
// browser-session request with no Bearer/API-key header resolved no
// identity and the proxy returned 401.
func TestObservabilityAuthorizer_HonorsBrowserSessionUser(t *testing.T) {
	authz := observabilityAuthorizer{
		authn: stubAuthenticator{err: errNoToken}, // token auth would fail
		authz: stubAuthorizer{allowed: true, persona: "admin"},
	}

	// Simulate browserauth.Lift having resolved a session cookie.
	ctx := middleware.WithPreAuthenticatedUser(context.Background(), &middleware.UserInfo{
		UserID: "u-1",
		Email:  "admin@example.com",
		Roles:  []string{"admin"},
	})

	dec := authz.Authorize(ctx)
	if !dec.Authenticated {
		t.Fatal("Authenticated=false for browser-session user: proxy would 401 and redirect to login")
	}
	if !dec.Allowed {
		t.Fatal("Allowed=false: admin persona with observability:read should be permitted")
	}
	if dec.UserID != "u-1" || dec.Email != "admin@example.com" {
		t.Fatalf("identity mismatch: %+v", dec)
	}
	if dec.Persona != "admin" {
		t.Fatalf("persona = %q, want admin", dec.Persona)
	}
}

// TestObservabilityAuthorizer_FallsBackToToken verifies the token path still
// works when no browser-session user is present (programmatic callers).
func TestObservabilityAuthorizer_FallsBackToToken(t *testing.T) {
	authz := observabilityAuthorizer{
		authn: stubAuthenticator{info: &middleware.UserInfo{UserID: "svc", Roles: []string{"admin"}}},
		authz: stubAuthorizer{allowed: true, persona: "admin"},
	}

	dec := authz.Authorize(context.Background())
	if !dec.Authenticated || dec.UserID != "svc" {
		t.Fatalf("token fallback failed: %+v", dec)
	}
}

// TestObservabilityAuthorizer_NoCredentials verifies the authorizer denies
// when neither a cookie user nor a token resolves, so the proxy returns 401.
func TestObservabilityAuthorizer_NoCredentials(t *testing.T) {
	authz := observabilityAuthorizer{
		authn: stubAuthenticator{err: errNoToken},
		authz: stubAuthorizer{allowed: true},
	}

	if dec := authz.Authorize(context.Background()); dec.Authenticated {
		t.Fatal("Authenticated=true with no credentials; want false")
	}
}

// TestObservabilityAuthorizer_CannotBeChecked: a credential that could not be
// checked is answered 503, so a dashboard keeps it and asks again.
func TestObservabilityAuthorizer_CannotBeChecked(t *testing.T) {
	for want, err := range map[int]error{
		http.StatusServiceUnavailable: fmt.Errorf("the key store: %w", middleware.ErrValidationUnavailable),
		http.StatusUnauthorized:       errNoToken,
	} {
		h, newErr := proxy.New(proxy.Config{}, observabilityAuthorizer{authn: stubAuthenticator{err: err}, authz: stubAuthorizer{allowed: true}})
		if newErr != nil {
			t.Fatal(newErr)
		}
		mux := http.NewServeMux()
		h.Register(mux)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/observability/query?query=up", http.NoBody))
		if w.Code != want || (want == http.StatusServiceUnavailable) != strings.Contains(w.Body.String(), "could not be checked") {
			t.Errorf("%v: %d %s; want %d", err, w.Code, w.Body.String(), want)
		}
	}
}

// TestObservabilityAuthorizer_NilAuthnNoCookie covers the branch where no
// token authenticator is wired and there is no cookie user.
func TestObservabilityAuthorizer_NilAuthnNoCookie(t *testing.T) {
	authz := observabilityAuthorizer{authn: nil, authz: stubAuthorizer{allowed: true}}
	if dec := authz.Authorize(context.Background()); dec.Authenticated {
		t.Fatal("Authenticated=true with nil authenticator and no cookie; want false")
	}
}

// TestObservabilityAuthMiddleware covers both the nil and non-nil
// browser-session-authenticator branches of the platform accessor.
func TestObservabilityAuthMiddleware(t *testing.T) {
	serve := func(mw func(http.Handler) http.Handler) bool {
		served := false
		next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { served = true })
		mw(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody))
		return served
	}

	if !serve((&Platform{}).ObservabilityAuthMiddleware()) {
		t.Fatal("nil browser-session path did not reach next handler")
	}

	// A zero-value authenticator is non-nil; with no cookie it resolves
	// nobody, so the request still passes through.
	p := &Platform{browserSession: browserauth.NewSession(nil, &browsersession.Authenticator{})}
	if !serve(p.ObservabilityAuthMiddleware()) {
		t.Fatal("non-nil browser-session path did not reach next handler")
	}
}
