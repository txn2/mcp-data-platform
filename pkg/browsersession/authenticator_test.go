package browsersession

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

func TestAuthenticatorValidCookie(t *testing.T) {
	cfg := CookieConfig{Key: testKey(), TTL: time.Hour}
	claims := SessionClaims{UserID: "u1", Email: "u@b.com", Roles: []string{"admin"}}

	token, err := SignSession(claims, &cfg)
	if err != nil {
		t.Fatalf("SignSession: %v", err)
	}

	auth := NewAuthenticator(cfg)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: token, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})

	info, err := auth.AuthenticateHTTP(req)
	if err != nil {
		t.Fatalf("AuthenticateHTTP: %v", err)
	}
	if info == nil {
		t.Fatal("expected non-nil UserInfo")
	}
	if info.UserID != "u1" {
		t.Errorf("UserID = %q, want %q", info.UserID, "u1")
	}
	if info.Email != "u@b.com" {
		t.Errorf("Email = %q, want %q", info.Email, "u@b.com")
	}
	if info.AuthType != "browser_session" {
		t.Errorf("AuthType = %q, want %q", info.AuthType, "browser_session")
	}
	if len(info.Roles) != 1 || info.Roles[0] != "admin" {
		t.Errorf("Roles = %v, want [admin]", info.Roles)
	}
}

func TestAuthenticatorNoCookie(t *testing.T) {
	cfg := CookieConfig{Key: testKey()}
	auth := NewAuthenticator(cfg)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)

	info, err := auth.AuthenticateHTTP(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info != nil {
		t.Error("expected nil for no cookie")
	}
}

func TestAuthenticatorExpiredCookie(t *testing.T) {
	cfg := CookieConfig{Key: testKey(), TTL: -time.Hour}
	token, _ := SignSession(SessionClaims{UserID: "u"}, &cfg)

	auth := NewAuthenticator(CookieConfig{Key: testKey()})

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: token, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})

	info, err := auth.AuthenticateHTTP(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info != nil {
		t.Error("expected nil for expired cookie")
	}
}

func TestAuthenticatorMalformedCookie(t *testing.T) {
	auth := NewAuthenticator(CookieConfig{Key: testKey()})

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: "not-a-jwt", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})

	info, err := auth.AuthenticateHTTP(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info != nil {
		t.Error("expected nil for malformed cookie")
	}
}

func TestAuthenticatorWrongKey(t *testing.T) {
	cfg := CookieConfig{Key: testKey(), TTL: time.Hour}
	token, _ := SignSession(SessionClaims{UserID: "u"}, &cfg)

	wrongKey := []byte("different-key-at-least-32-bytes-long!!!")
	auth := NewAuthenticator(CookieConfig{Key: wrongKey})

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: token, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})

	info, err := auth.AuthenticateHTTP(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info != nil {
		t.Error("expected nil for wrong key")
	}
}

func TestExtractIDTokenValidCookie(t *testing.T) {
	cfg := CookieConfig{Key: testKey(), TTL: time.Hour}
	claims := SessionClaims{
		UserID:  "u1",
		IDToken: "eyJhbGciOiJSUzI1NiJ9.test-id-token",
	}
	token, err := SignSession(claims, &cfg)
	if err != nil {
		t.Fatalf("SignSession: %v", err)
	}

	auth := NewAuthenticator(cfg)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: token, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})

	idToken := auth.ExtractIDToken(req)
	if idToken != claims.IDToken {
		t.Errorf("ExtractIDToken = %q, want %q", idToken, claims.IDToken)
	}
}

func TestExtractIDTokenNoCookie(t *testing.T) {
	auth := NewAuthenticator(CookieConfig{Key: testKey()})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)

	idToken := auth.ExtractIDToken(req)
	if idToken != "" {
		t.Errorf("ExtractIDToken = %q, want empty", idToken)
	}
}

func TestExtractIDTokenNoIDToken(t *testing.T) {
	cfg := CookieConfig{Key: testKey(), TTL: time.Hour}
	claims := SessionClaims{UserID: "u1"}
	token, err := SignSession(claims, &cfg)
	if err != nil {
		t.Fatalf("SignSession: %v", err)
	}

	auth := NewAuthenticator(cfg)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: token, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})

	idToken := auth.ExtractIDToken(req)
	if idToken != "" {
		t.Errorf("ExtractIDToken = %q, want empty for session without id_token", idToken)
	}
}

func TestExtractIDTokenExpiredCookie(t *testing.T) {
	cfg := CookieConfig{Key: testKey(), TTL: -time.Hour}
	token, _ := SignSession(SessionClaims{UserID: "u", IDToken: "some-token"}, &cfg)

	auth := NewAuthenticator(CookieConfig{Key: testKey()})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: token, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})

	idToken := auth.ExtractIDToken(req)
	if idToken != "" {
		t.Errorf("ExtractIDToken = %q, want empty for expired cookie", idToken)
	}
}

func TestAuthenticatorCustomCookieName(t *testing.T) {
	cfg := CookieConfig{Name: "custom_session", Key: testKey(), TTL: time.Hour}
	token, _ := SignSession(SessionClaims{UserID: "u"}, &cfg)

	auth := NewAuthenticator(cfg)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: "custom_session", Value: token, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})

	info, err := auth.AuthenticateHTTP(req)
	if err != nil {
		t.Fatalf("AuthenticateHTTP: %v", err)
	}
	if info == nil {
		t.Fatal("expected non-nil UserInfo")
	}
	if info.UserID != "u" {
		t.Errorf("UserID = %q, want %q", info.UserID, "u")
	}
}

// A session judge refuses a validly signed cookie and replaces the roles it
// carries (#2092).
func TestAuthenticateHTTP_AdmitJudgesTheSession(t *testing.T) {
	cfg := CookieConfig{Name: "s", Key: []byte("0123456789abcdef0123456789abcdef"), TTL: time.Hour}
	signed, err := SignSession(SessionClaims{UserID: "ext:a1", Email: "x@example.com", Roles: []string{"old"}}, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := func() *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		r.AddCookie(&http.Cookie{Name: "s", Value: signed, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
		return r
	}
	a := NewAuthenticator(cfg)
	if info, _ := a.AuthenticateHTTP(req()); info == nil || info.Roles[0] != "old" {
		t.Fatalf("without a judge: %+v", info)
	}
	a.SetResolve(func(_ context.Context, in *middleware.UserInfo) *middleware.UserInfo {
		out := *in
		out.Roles = []string{"now"}
		return &out
	})
	if info, _ := a.AuthenticateHTTP(req()); info == nil || info.Roles[0] != "now" {
		t.Fatalf("admitted: %+v, want the judge's roles", info)
	}
	a.SetResolve(func(context.Context, *middleware.UserInfo) *middleware.UserInfo { return nil })
	if info, err := a.AuthenticateHTTP(req()); info != nil || err != nil {
		t.Fatalf("refused: %+v %v, want unauthenticated", info, err)
	}
}

// A session carries the claim exactly as its provider stated it, and nothing
// when the provider sent none: an alias and an assigned persona are matched
// only on a stated yes (#2269, #2883).
func TestAuthenticator_EmailVerifiedClaim(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name    string
		claim   *bool
		present bool
	}{
		{"not sent", nil, false},
		{"verified", &yes, true},
		{"said not verified", &no, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := CookieConfig{Key: testKey()}
			token, err := SignSession(SessionClaims{UserID: "u1", Email: "a@example.com", EmailVerified: tc.claim}, &cfg)
			if err != nil {
				t.Fatalf("SignSession: %v", err)
			}
			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
			req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: token}) // #nosec G124 -- a request's cookie: name and value are all it sends
			info, err := NewAuthenticator(cfg).AuthenticateHTTP(req)
			if err != nil {
				t.Fatalf("AuthenticateHTTP: %v", err)
			}
			got, ok := info.Claims[ClaimEmailVerified]
			if ok != tc.present {
				t.Fatalf("claim present = %v, want %v (%v)", ok, tc.present, info.Claims)
			}
			if verified, _ := got.(bool); tc.present && verified != *tc.claim {
				t.Errorf("claim = %v, want %v", got, *tc.claim)
			}
		})
	}
}
