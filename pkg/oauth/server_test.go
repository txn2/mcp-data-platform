package oauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	testServerUserID   = "user-123"
	testDCRRequestBody = `{"client_name":"Test","redirect_uris":["http://localhost:8080"]}`
	testClientID       = "client-123"
	testRedirectURI    = "http://localhost:8080/callback"
	testDBError        = "database error"
	testScopeRead      = "read"
	testSecret         = "secret"
	errCreateServer    = "failed to create server: %v"
)

func TestNewServer(t *testing.T) {
	t.Run("default config", func(t *testing.T) {
		storage := &mockStorage{}
		server, err := NewServer(ServerConfig{}, storage)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if server == nil {
			t.Fatal("expected non-nil server")
		}
		if server.config.AccessTokenTTL != 1*time.Hour {
			t.Errorf("expected AccessTokenTTL 1h, got %v", server.config.AccessTokenTTL)
		}
		if server.config.RefreshTokenTTL != 24*time.Hour*30 {
			t.Errorf("expected RefreshTokenTTL 30d, got %v", server.config.RefreshTokenTTL)
		}
		if server.config.AuthCodeTTL != 10*time.Minute {
			t.Errorf("expected AuthCodeTTL 10m, got %v", server.config.AuthCodeTTL)
		}
	})

	t.Run("with DCR enabled", func(t *testing.T) {
		storage := &mockStorage{}
		server, err := NewServer(ServerConfig{
			DCR: DCRConfig{Enabled: true},
		}, storage)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if server.dcr == nil {
			t.Error("expected DCR service to be initialized")
		}
	})

	t.Run("DCR invalid pattern", func(t *testing.T) {
		storage := &mockStorage{}
		_, err := NewServer(ServerConfig{
			DCR: DCRConfig{
				Enabled:                 true,
				AllowedRedirectPatterns: []string{`[invalid`},
			},
		}, storage)
		if err == nil {
			t.Error("expected error for invalid DCR pattern")
		}
	})
}

// An identity provider that does not answer must not hold a sign-in for ever.
func TestNewServer_GivesUpOnASilentProvider(t *testing.T) {
	server, err := NewServer(ServerConfig{}, &mockStorage{})
	if err != nil {
		t.Fatal(err)
	}
	if got := server.httpClient.Timeout; got != 30*time.Second {
		t.Errorf("a request to the provider may take %s; want 30s", got)
	}
}

func TestServerAuthorize(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	t.Run("successful authorization", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
			RedirectURIs: []string{testRedirectURI},
			Active:       true,
			RequirePKCE:  false,
		}
		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			saveAuthorizationCodeFunc: func(_ context.Context, _ *AuthorizationCode) error {
				return nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		code, err := server.Authorize(ctx, AuthorizationRequest{
			ResponseType: "code",
			ClientID:     testClientID,
			RedirectURI:  testRedirectURI,
			Scope:        testScopeRead,
		}, testServerUserID, map[string]any{"role": "admin"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if code == "" {
			t.Error("expected non-empty code")
		}
		if len(code) < 32 {
			t.Errorf("auth code too short for sufficient entropy: len=%d, want >= 32", len(code))
		}
	})

	t.Run("invalid client", func(t *testing.T) {
		storage := &mockStorage{}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Authorize(ctx, AuthorizationRequest{
			ResponseType: "code",
			ClientID:     "invalid",
			RedirectURI:  testRedirectURI,
		}, testServerUserID, nil)

		if err == nil {
			t.Error("expected error for invalid client")
		}
	})

	t.Run("inactive client", func(t *testing.T) {
		client := &Client{
			ClientID: testClientID,
			Active:   false,
		}
		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Authorize(ctx, AuthorizationRequest{
			ResponseType: "code",
			ClientID:     testClientID,
			RedirectURI:  testRedirectURI,
		}, testServerUserID, nil)

		if err == nil {
			t.Error("expected error for inactive client")
		}
	})
}

func TestServerAuthorize_Validation(t *testing.T) {
	ctx := context.Background()

	t.Run("invalid redirect URI", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			RedirectURIs: []string{testRedirectURI},
			Active:       true,
		}
		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Authorize(ctx, AuthorizationRequest{
			ResponseType: "code",
			ClientID:     testClientID,
			RedirectURI:  "http://attacker.com/callback",
		}, testServerUserID, nil)

		if err == nil {
			t.Error("expected error for invalid redirect URI")
		}
	})

	t.Run("unsupported response type", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			RedirectURIs: []string{testRedirectURI},
			Active:       true,
		}
		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Authorize(ctx, AuthorizationRequest{
			ResponseType: "token",
			ClientID:     testClientID,
			RedirectURI:  testRedirectURI,
		}, testServerUserID, nil)

		if err == nil {
			t.Error("expected error for unsupported response type")
		}
	})

	t.Run("PKCE required but missing", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			RedirectURIs: []string{testRedirectURI},
			Active:       true,
			RequirePKCE:  true,
		}
		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Authorize(ctx, AuthorizationRequest{
			ResponseType: "code",
			ClientID:     testClientID,
			RedirectURI:  testRedirectURI,
		}, testServerUserID, nil)

		if err == nil {
			t.Error("expected error for missing PKCE")
		}
	})

	t.Run("PKCE invalid method", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			RedirectURIs: []string{testRedirectURI},
			Active:       true,
			RequirePKCE:  true,
		}
		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Authorize(ctx, AuthorizationRequest{
			ResponseType:        "code",
			ClientID:            testClientID,
			RedirectURI:         testRedirectURI,
			CodeChallenge:       "challenge",
			CodeChallengeMethod: "invalid",
		}, testServerUserID, nil)

		if err == nil {
			t.Error("expected error for invalid PKCE method")
		}
	})

	// #892: a client that does not require PKCE but voluntarily supplies a
	// code_challenge must still be held to S256 at /authorize. Otherwise the
	// plain challenge passes here and only fails closed at token exchange.
	t.Run("plain rejected even when PKCE not required", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			RedirectURIs: []string{testRedirectURI},
			Active:       true,
			RequirePKCE:  false,
		}
		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			saveAuthorizationCodeFunc: func(_ context.Context, _ *AuthorizationCode) error {
				return nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Authorize(ctx, AuthorizationRequest{
			ResponseType:        "code",
			ClientID:            testClientID,
			RedirectURI:         testRedirectURI,
			CodeChallenge:       "challenge",
			CodeChallengeMethod: "plain",
		}, testServerUserID, nil)

		if err == nil {
			t.Error("expected error for plain method on non-PKCE-required client")
		}
	})
}

func TestServerToken(t *testing.T) {
	ctx := context.Background()

	t.Run("unsupported grant type", func(t *testing.T) {
		storage := &mockStorage{}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType: "password",
		})

		if err == nil {
			t.Error("expected error for unsupported grant type")
		}
	})
}

func TestServerRegisterClient(t *testing.T) {
	ctx := context.Background()

	t.Run("DCR disabled", func(t *testing.T) {
		storage := &mockStorage{}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.RegisterClient(ctx, DCRRequest{
			ClientName:   "Test",
			RedirectURIs: []string{"http://localhost:8080"},
		})

		if err == nil {
			t.Error("expected error when DCR is disabled")
		}
	})

	t.Run("DCR enabled", func(t *testing.T) {
		storage := &mockStorage{}
		server, _ := NewServer(ServerConfig{
			DCR: DCRConfig{
				Enabled:                 true,
				AllowedRedirectPatterns: []string{`^http://localhost.*`},
			},
		}, storage)

		resp, err := server.RegisterClient(ctx, DCRRequest{
			ClientName:   "Test",
			RedirectURIs: []string{"http://localhost:8080"},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.ClientID == "" {
			t.Error("expected non-empty client_id")
		}
		if resp.ClientSecret == "" {
			t.Error("expected non-empty client_secret")
		}
		if len(resp.RedirectURIs) != 1 || resp.RedirectURIs[0] != "http://localhost:8080" {
			t.Errorf("expected RedirectURIs=[http://localhost:8080], got %v", resp.RedirectURIs)
		}
	})
}

func TestServerHTTPHandlers(t *testing.T) {
	storage := &mockStorage{}
	server, _ := NewServer(ServerConfig{
		Issuer: "http://localhost:8080",
		DCR:    DCRConfig{Enabled: true},
	}, storage)

	t.Run("metadata endpoint", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/.well-known/oauth-authorization-server", http.NoBody)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}
		if !strings.Contains(w.Body.String(), "issuer") {
			t.Error("expected issuer in response")
		}

		// #892: metadata must advertise S256 only, not plain.
		var meta struct {
			CodeChallengeMethodsSupported []string `json:"code_challenge_methods_supported"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &meta); err != nil {
			t.Fatalf("failed to decode metadata: %v", err)
		}
		if !reflect.DeepEqual(meta.CodeChallengeMethodsSupported, []string{"S256"}) {
			t.Errorf("expected code_challenge_methods_supported=[S256], got %v", meta.CodeChallengeMethodsSupported)
		}
	})

	t.Run("metadata endpoint advertises paths without oauth prefix", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/.well-known/oauth-authorization-server", http.NoBody)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		body := w.Body.String()
		// Should advertise paths without /oauth prefix for Claude Desktop compatibility
		if !strings.Contains(body, `"authorization_endpoint":"http://localhost:8080/authorize"`) {
			t.Errorf("expected authorization_endpoint without /oauth prefix, got: %s", body)
		}
		if !strings.Contains(body, `"token_endpoint":"http://localhost:8080/token"`) {
			t.Errorf("expected token_endpoint without /oauth prefix, got: %s", body)
		}
		if !strings.Contains(body, `"registration_endpoint":"http://localhost:8080/register"`) {
			t.Errorf("expected registration_endpoint without /oauth prefix, got: %s", body)
		}
	})

	t.Run("token endpoint wrong method", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/oauth/token", http.NoBody)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("expected status 405, got %d", w.Code)
		}
	})

	t.Run("register endpoint wrong method", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/oauth/register", http.NoBody)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("expected status 405, got %d", w.Code)
		}
	})

	t.Run("not found", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/unknown", http.NoBody)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusNotFound {
			t.Errorf("expected status 404, got %d", w.Code)
		}
	})

	t.Run("token endpoint with form", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/token", strings.NewReader("grant_type=password"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", w.Code)
		}
	})
}

func TestServerHTTPHandlers_Register(t *testing.T) {
	storage := &mockStorage{}
	server, _ := NewServer(ServerConfig{
		Issuer: "http://localhost:8080",
		DCR: DCRConfig{
			Enabled:                 true,
			AllowedRedirectPatterns: []string{`^http://localhost.*`},
		},
	}, storage)

	t.Run("register endpoint with valid JSON", func(t *testing.T) {
		body := testDCRRequestBody
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/register", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusCreated {
			t.Errorf("expected status 201, got %d", w.Code)
		}
	})

	t.Run("register endpoint with invalid JSON", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/register", strings.NewReader("invalid"))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", w.Code)
		}
	})
}

func TestServerHTTPHandlersClaudeDesktopPaths(t *testing.T) {
	storage := &mockStorage{}
	server, _ := NewServer(ServerConfig{
		Issuer: "http://localhost:8080",
		DCR: DCRConfig{
			Enabled:                 true,
			AllowedRedirectPatterns: []string{`^http://localhost.*`},
		},
	}, storage)

	// Test paths without /oauth prefix (Claude Desktop compatibility)
	t.Run("token endpoint without oauth prefix", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/token", strings.NewReader("grant_type=password"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		// Should return 400 (bad request for unsupported grant), not 404
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", w.Code)
		}
	})

	t.Run("token endpoint without oauth prefix wrong method", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/token", http.NoBody)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("expected status 405, got %d", w.Code)
		}
	})

	t.Run("register endpoint without oauth prefix", func(t *testing.T) {
		body := testDCRRequestBody
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/register", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusCreated {
			t.Errorf("expected status 201, got %d", w.Code)
		}
	})

	t.Run("register endpoint without oauth prefix wrong method", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/register", http.NoBody)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("expected status 405, got %d", w.Code)
		}
	})

	t.Run("authorize endpoint without oauth prefix wrong method", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/authorize", http.NoBody)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("expected status 405, got %d", w.Code)
		}
	})

	t.Run("callback endpoint without oauth prefix wrong method", func(t *testing.T) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/callback", http.NoBody)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("expected status 405, got %d", w.Code)
		}
	})
}

func TestBuildAuthorizationURL(t *testing.T) {
	url := BuildAuthorizationURL(
		"http://localhost:8080",
		testClientID,
		"http://localhost:3000/callback",
		"read write",
		"state123",
	)

	if !strings.Contains(url, "client_id=client-123") {
		t.Error("expected client_id in URL")
	}
	if !strings.Contains(url, "response_type=code") {
		t.Error("expected response_type in URL")
	}
	if !strings.Contains(url, "code_challenge=") {
		t.Error("expected code_challenge in URL")
	}
	if !strings.Contains(url, "code_challenge_method=S256") {
		t.Error("expected code_challenge_method in URL")
	}
	// Verify path uses /authorize without /oauth prefix (Claude Desktop compatibility)
	if !strings.HasPrefix(url, "http://localhost:8080/authorize?") {
		t.Errorf("expected URL to use /authorize path (without /oauth prefix), got: %s", url)
	}
	if strings.Contains(url, "/oauth/authorize") {
		t.Errorf("expected URL without /oauth prefix, got: %s", url)
	}
}

func TestHandleAuthorizationCodeGrant(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	t.Run("successful authorization code grant", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
			RedirectURIs: []string{testRedirectURI},
			Active:       true,
		}
		authCode := &AuthorizationCode{
			ID:          "code-id-1",
			Code:        "valid-code",
			ClientID:    testClientID,
			UserID:      testServerUserID,
			UserClaims:  map[string]any{"role": "admin"},
			RedirectURI: testRedirectURI,
			Scope:       testScopeRead,
			ExpiresAt:   time.Now().Add(10 * time.Minute),
			Used:        false,
			CreatedAt:   time.Now(),
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
			deleteAuthorizationCodeFunc: func(_ context.Context, _ string) error {
				return nil
			},
			saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
				return nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		resp, err := server.Token(ctx, TokenRequest{
			GrantType:    "authorization_code",
			Code:         "valid-code",
			RedirectURI:  testRedirectURI,
			ClientID:     testClientID,
			ClientSecret: testSecret,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.AccessToken == "" {
			t.Error("expected non-empty access token")
		}
		if resp.RefreshToken == "" {
			t.Error("expected non-empty refresh token")
		}
		if resp.TokenType != "Bearer" {
			t.Errorf("expected token type Bearer, got %s", resp.TokenType)
		}
		if resp.ExpiresIn <= 0 {
			t.Errorf("expected ExpiresIn > 0, got %d", resp.ExpiresIn)
		}
		if resp.AccessToken == resp.RefreshToken {
			t.Error("access token and refresh token must be different")
		}
	})
}

func TestAuthorizationCodeConsumeFailureFailsGrant(t *testing.T) {
	// Single-use rests on the atomic consume: when it fails (storage error
	// or a concurrent exchange already consumed the code), the grant must
	// fail instead of issuing tokens for a possibly replayed code.
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		RedirectURIs: []string{testRedirectURI},
		Active:       true,
	}
	authCode := &AuthorizationCode{
		ID:          "code-id-consume",
		Code:        "consume-fail-code",
		ClientID:    testClientID,
		UserID:      testServerUserID,
		RedirectURI: testRedirectURI,
		Scope:       testScopeRead,
		ExpiresAt:   time.Now().Add(10 * time.Minute),
		CreatedAt:   time.Now(),
	}

	storage := &mockStorage{
		getClientFunc: func(_ context.Context, _ string) (*Client, error) {
			return client, nil
		},
		getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
			return authCode, nil
		},
		consumeAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
			return nil, errors.New(testDBError)
		},
	}
	server, _ := NewServer(ServerConfig{}, storage)

	_, err := server.Token(ctx, TokenRequest{
		GrantType:    "authorization_code",
		Code:         "consume-fail-code",
		RedirectURI:  testRedirectURI,
		ClientID:     testClientID,
		ClientSecret: testSecret,
	})
	if err == nil {
		t.Fatal("expected grant to fail when code consume fails")
	}
}

func TestHandleAuthorizationCodeGrant_Errors(t *testing.T) {
	ctx := context.Background()

	t.Run("invalid authorization code", func(t *testing.T) {
		storage := &mockStorage{
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return nil, fmt.Errorf("not found")
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType: "authorization_code",
			Code:      "invalid-code",
		})

		if err == nil {
			t.Error("expected error for invalid code")
		}
	})

	t.Run("authorization code already used", func(t *testing.T) {
		authCode := &AuthorizationCode{
			Code:        "used-code",
			ClientID:    testClientID,
			RedirectURI: testRedirectURI,
			Used:        true,
		}

		storage := &mockStorage{
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:   "authorization_code",
			Code:        "used-code",
			ClientID:    testClientID,
			RedirectURI: testRedirectURI,
		})

		if err == nil {
			t.Error("expected error for used code")
		}
	})
}

func TestHandleAuthorizationCodeGrant_Validation(t *testing.T) {
	ctx := context.Background()

	t.Run("authorization code expired", func(t *testing.T) {
		authCode := &AuthorizationCode{
			Code:        "expired-code",
			ClientID:    testClientID,
			RedirectURI: testRedirectURI,
			ExpiresAt:   time.Now().Add(-time.Hour),
			Used:        false,
		}

		storage := &mockStorage{
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:   "authorization_code",
			Code:        "expired-code",
			ClientID:    testClientID,
			RedirectURI: testRedirectURI,
		})

		if err == nil {
			t.Error("expected error for expired code")
		}
	})

	t.Run("client_id mismatch", func(t *testing.T) {
		authCode := &AuthorizationCode{
			Code:        "valid-code",
			ClientID:    testClientID,
			RedirectURI: testRedirectURI,
			ExpiresAt:   time.Now().Add(10 * time.Minute),
			Used:        false,
		}

		storage := &mockStorage{
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:   "authorization_code",
			Code:        "valid-code",
			ClientID:    "other-client",
			RedirectURI: testRedirectURI,
		})

		if err == nil {
			t.Error("expected error for client_id mismatch")
		}
	})

	t.Run("redirect_uri mismatch", func(t *testing.T) {
		authCode := &AuthorizationCode{
			Code:        "valid-code",
			ClientID:    testClientID,
			RedirectURI: testRedirectURI,
			ExpiresAt:   time.Now().Add(10 * time.Minute),
			Used:        false,
		}

		storage := &mockStorage{
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:   "authorization_code",
			Code:        "valid-code",
			ClientID:    testClientID,
			RedirectURI: "http://attacker.com/callback",
		})

		if err == nil {
			t.Error("expected error for redirect_uri mismatch")
		}
	})
}

func TestHandleAuthorizationCodeGrant_Loopback(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	t.Run("loopback redirect_uri with different port succeeds", func(t *testing.T) {
		// RFC 8252 Section 7.3: loopback URIs match by scheme+host only.
		// Code was issued with one dynamic port, token exchange uses another.
		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
			RedirectURIs: []string{"http://localhost"},
			Active:       true,
		}
		authCode := &AuthorizationCode{
			Code:        "loopback-code",
			ClientID:    testClientID,
			UserID:      testServerUserID,
			UserClaims:  map[string]any{"role": "admin"},
			RedirectURI: "http://localhost:52431/callback",
			Scope:       testScopeRead,
			ExpiresAt:   time.Now().Add(10 * time.Minute),
			Used:        false,
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
			deleteAuthorizationCodeFunc: func(_ context.Context, _ string) error {
				return nil
			},
			saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
				return nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		resp, err := server.Token(ctx, TokenRequest{
			GrantType:    "authorization_code",
			Code:         "loopback-code",
			RedirectURI:  "http://localhost:52431/callback",
			ClientID:     testClientID,
			ClientSecret: testSecret,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.AccessToken == "" {
			t.Error("expected non-empty access token")
		}
	})

	t.Run("loopback redirect_uri port variation in token exchange", func(t *testing.T) {
		// Code stored with port 52431, token exchange uses port 63000.
		// Both are loopback, so this should succeed per RFC 8252.
		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
			RedirectURIs: []string{"http://127.0.0.1"},
			Active:       true,
		}
		authCode := &AuthorizationCode{
			Code:        "loopback-port-code",
			ClientID:    testClientID,
			UserID:      testServerUserID,
			RedirectURI: "http://127.0.0.1:52431/callback",
			Scope:       testScopeRead,
			ExpiresAt:   time.Now().Add(10 * time.Minute),
			Used:        false,
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
			deleteAuthorizationCodeFunc: func(_ context.Context, _ string) error {
				return nil
			},
			saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
				return nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		resp, err := server.Token(ctx, TokenRequest{
			GrantType:    "authorization_code",
			Code:         "loopback-port-code",
			RedirectURI:  "http://127.0.0.1:63000/callback",
			ClientID:     testClientID,
			ClientSecret: testSecret,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.AccessToken == "" {
			t.Error("expected non-empty access token")
		}
	})
}

func TestHandleAuthorizationCodeGrant_PKCE(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	t.Run("invalid client credentials", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
		}
		authCode := &AuthorizationCode{
			Code:        "valid-code",
			ClientID:    testClientID,
			RedirectURI: testRedirectURI,
			ExpiresAt:   time.Now().Add(10 * time.Minute),
			Used:        false,
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:    "authorization_code",
			Code:         "valid-code",
			ClientID:     testClientID,
			ClientSecret: "wrong-secret",
			RedirectURI:  testRedirectURI,
		})

		if err == nil {
			t.Error("expected error for invalid client credentials")
		}
	})

	t.Run("PKCE verification with valid verifier", func(t *testing.T) {
		codeVerifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
		codeChallenge, _ := GenerateCodeChallenge(codeVerifier, PKCEMethodS256)

		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
			RedirectURIs: []string{testRedirectURI},
			Active:       true,
		}
		authCode := &AuthorizationCode{
			Code:          "pkce-code",
			ClientID:      testClientID,
			UserID:        testServerUserID,
			RedirectURI:   testRedirectURI,
			CodeChallenge: codeChallenge,
			ExpiresAt:     time.Now().Add(10 * time.Minute),
			Used:          false,
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
			deleteAuthorizationCodeFunc: func(_ context.Context, _ string) error {
				return nil
			},
			saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
				return nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		resp, err := server.Token(ctx, TokenRequest{
			GrantType:    "authorization_code",
			Code:         "pkce-code",
			ClientID:     testClientID,
			ClientSecret: testSecret,
			RedirectURI:  testRedirectURI,
			CodeVerifier: codeVerifier,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.AccessToken == "" {
			t.Error("expected non-empty access token")
		}
	})

	t.Run("PKCE verification missing verifier", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
		}
		authCode := &AuthorizationCode{
			Code:          "pkce-code",
			ClientID:      testClientID,
			RedirectURI:   testRedirectURI,
			CodeChallenge: "some-challenge",
			ExpiresAt:     time.Now().Add(10 * time.Minute),
			Used:          false,
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:    "authorization_code",
			Code:         "pkce-code",
			ClientID:     testClientID,
			ClientSecret: testSecret,
			RedirectURI:  testRedirectURI,
		})

		if err == nil {
			t.Error("expected error for missing code_verifier")
		}
	})

	t.Run("PKCE verification invalid verifier", func(t *testing.T) {
		correctVerifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
		codeChallenge, _ := GenerateCodeChallenge(correctVerifier, PKCEMethodS256)

		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
			Active:       true,
		}
		authCode := &AuthorizationCode{
			Code:          "pkce-code",
			ClientID:      testClientID,
			RedirectURI:   testRedirectURI,
			CodeChallenge: codeChallenge,
			ExpiresAt:     time.Now().Add(10 * time.Minute),
			Used:          false,
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
				return authCode, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:    "authorization_code",
			Code:         "pkce-code",
			ClientID:     testClientID,
			ClientSecret: testSecret,
			RedirectURI:  testRedirectURI,
			CodeVerifier: "wrong-verifier-that-does-not-match",
		})

		if err == nil {
			t.Error("expected error for invalid code_verifier")
		}
	})
}

func TestHandleRefreshTokenGrant(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	t.Run("successful refresh token grant", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
			Active:       true,
		}
		refreshToken := &RefreshToken{
			ID:         "token-id-1",
			Token:      "valid-refresh-token",
			ClientID:   testClientID,
			UserID:     testServerUserID,
			UserClaims: map[string]any{"role": "admin"},
			Scope:      testScopeRead,
			ExpiresAt:  time.Now().Add(24 * time.Hour),
			CreatedAt:  time.Now(),
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
				return refreshToken, nil
			},
			deleteRefreshTokenFunc: func(_ context.Context, _ string) error {
				return nil
			},
			saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
				return nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		resp, err := server.Token(ctx, TokenRequest{
			GrantType:    "refresh_token",
			RefreshToken: "valid-refresh-token",
			ClientID:     testClientID,
			ClientSecret: testSecret,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.AccessToken == "" {
			t.Error("expected non-empty access token")
		}
		if resp.RefreshToken == "" {
			t.Error("expected non-empty refresh token (rotated)")
		}
		if resp.RefreshToken == "valid-refresh-token" {
			t.Error("new refresh token must differ from old (rotation)")
		}
		if resp.TokenType != "Bearer" {
			t.Errorf("expected token type Bearer, got %s", resp.TokenType)
		}
		if resp.ExpiresIn <= 0 {
			t.Errorf("expected ExpiresIn > 0, got %d", resp.ExpiresIn)
		}
	})
}

func TestHandleRefreshTokenGrant_Errors(t *testing.T) {
	ctx := context.Background()

	t.Run("invalid refresh token", func(t *testing.T) {
		storage := &mockStorage{
			getRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
				return nil, fmt.Errorf("not found")
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:    "refresh_token",
			RefreshToken: "invalid-token",
		})

		if err == nil {
			t.Error("expected error for invalid refresh token")
		}
	})

	t.Run("expired refresh token", func(t *testing.T) {
		refreshToken := &RefreshToken{
			Token:     "expired-token",
			ClientID:  testClientID,
			ExpiresAt: time.Now().Add(-time.Hour),
		}

		storage := &mockStorage{
			getRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
				return refreshToken, nil
			},
			deleteRefreshTokenFunc: func(_ context.Context, _ string) error {
				return nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:    "refresh_token",
			RefreshToken: "expired-token",
			ClientID:     testClientID,
		})

		if err == nil {
			t.Error("expected error for expired refresh token")
		}
	})

	t.Run("client_id mismatch", func(t *testing.T) {
		refreshToken := &RefreshToken{
			Token:     "valid-token",
			ClientID:  testClientID,
			ExpiresAt: time.Now().Add(24 * time.Hour),
		}

		storage := &mockStorage{
			getRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
				return refreshToken, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:    "refresh_token",
			RefreshToken: "valid-token",
			ClientID:     "other-client",
		})

		if err == nil {
			t.Error("expected error for client_id mismatch")
		}
	})
}

func TestHandleRefreshTokenGrant_Credentials(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	t.Run("invalid client credentials", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
		}
		refreshToken := &RefreshToken{
			Token:     "valid-token",
			ClientID:  testClientID,
			ExpiresAt: time.Now().Add(24 * time.Hour),
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
				return refreshToken, nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		_, err := server.Token(ctx, TokenRequest{
			GrantType:    "refresh_token",
			RefreshToken: "valid-token",
			ClientID:     testClientID,
			ClientSecret: "wrong-secret",
		})

		if err == nil {
			t.Error("expected error for invalid client credentials")
		}
	})

	t.Run("refresh token with scope override", func(t *testing.T) {
		client := &Client{
			ClientID:     testClientID,
			ClientSecret: string(hashedSecret),
			Active:       true,
		}
		refreshToken := &RefreshToken{
			Token:     "valid-token",
			ClientID:  testClientID,
			UserID:    testServerUserID,
			Scope:     "read write",
			ExpiresAt: time.Now().Add(24 * time.Hour),
		}

		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
				return refreshToken, nil
			},
			deleteRefreshTokenFunc: func(_ context.Context, _ string) error {
				return nil
			},
			saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
				return nil
			},
		}
		server, _ := NewServer(ServerConfig{}, storage)

		resp, err := server.Token(ctx, TokenRequest{
			GrantType:    "refresh_token",
			RefreshToken: "valid-token",
			ClientID:     testClientID,
			ClientSecret: testSecret,
			Scope:        testScopeRead,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.Scope != testScopeRead {
			t.Errorf("expected scope 'read', got %q", resp.Scope)
		}
	})
}

func TestTokenEndpointBasicAuth(t *testing.T) {
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)
	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		RedirectURIs: []string{testRedirectURI},
		Active:       true,
	}
	authCode := &AuthorizationCode{
		Code:        "valid-code",
		ClientID:    testClientID,
		UserID:      testServerUserID,
		RedirectURI: testRedirectURI,
		ExpiresAt:   time.Now().Add(10 * time.Minute),
		Used:        false,
	}

	storage := &mockStorage{
		getClientFunc: func(_ context.Context, _ string) (*Client, error) {
			return client, nil
		},
		getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
			return authCode, nil
		},
		deleteAuthorizationCodeFunc: func(_ context.Context, _ string) error {
			return nil
		},
		saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
			return nil
		},
	}
	server, _ := NewServer(ServerConfig{Issuer: "http://localhost:8080"}, storage)

	body := "grant_type=authorization_code&code=valid-code&redirect_uri=http://localhost:8080/callback"
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/token", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(testClientID, testSecret)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestStartCleanupRoutine(t *testing.T) {
	var mu sync.Mutex
	cleanupCodesCalled := false
	cleanupTokensCalled := false

	storage := &mockStorage{
		cleanupExpiredCodesFunc: func(_ context.Context) error {
			mu.Lock()
			cleanupCodesCalled = true
			mu.Unlock()
			return nil
		},
		cleanupExpiredTokensFunc: func(_ context.Context) error {
			mu.Lock()
			cleanupTokensCalled = true
			mu.Unlock()
			return nil
		},
	}
	server, _ := NewServer(ServerConfig{}, storage)

	ctx, cancel := context.WithCancel(context.Background())
	server.StartCleanupRoutine(ctx, 50*time.Millisecond)

	// Wait for at least one cleanup cycle
	time.Sleep(100 * time.Millisecond)
	cancel()

	// Give the goroutine time to stop
	time.Sleep(20 * time.Millisecond)

	mu.Lock()
	codesCalled := cleanupCodesCalled
	tokensCalled := cleanupTokensCalled
	mu.Unlock()

	if !codesCalled {
		t.Error("expected cleanup expired codes to be called")
	}
	if !tokensCalled {
		t.Error("expected cleanup expired tokens to be called")
	}
}

func TestStartCleanupRoutine_HandlesErrors(t *testing.T) {
	storage := &mockStorage{
		cleanupExpiredCodesFunc: func(_ context.Context) error {
			return errors.New("codes cleanup error")
		},
		cleanupExpiredTokensFunc: func(_ context.Context) error {
			return errors.New("tokens cleanup error")
		},
	}
	server, err := NewServer(ServerConfig{}, storage)
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	server.StartCleanupRoutine(ctx, 10*time.Millisecond)

	// Wait for the ticker to fire at least once.
	time.Sleep(50 * time.Millisecond)
	cancel()

	// Give the goroutine time to stop. No panic or deadlock = success.
	time.Sleep(20 * time.Millisecond)
}

func TestAuthorizeSaveCodeError(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		RedirectURIs: []string{testRedirectURI},
		Active:       true,
		RequirePKCE:  false,
	}
	storage := &mockStorage{
		getClientFunc: func(_ context.Context, _ string) (*Client, error) {
			return client, nil
		},
		saveAuthorizationCodeFunc: func(_ context.Context, _ *AuthorizationCode) error {
			return errors.New(testDBError)
		},
	}
	server, _ := NewServer(ServerConfig{}, storage)

	_, err := server.Authorize(ctx, AuthorizationRequest{
		ResponseType: "code",
		ClientID:     testClientID,
		RedirectURI:  testRedirectURI,
		Scope:        testScopeRead,
	}, testServerUserID, nil)

	if err == nil {
		t.Error("expected error for save failure")
	}
}

func TestGenerateTokensSaveRefreshError(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		RedirectURIs: []string{testRedirectURI},
		Active:       true,
	}
	authCode := &AuthorizationCode{
		Code:        "valid-code",
		ClientID:    testClientID,
		UserID:      testServerUserID,
		RedirectURI: testRedirectURI,
		ExpiresAt:   time.Now().Add(10 * time.Minute),
		Used:        false,
	}

	storage := &mockStorage{
		getClientFunc: func(_ context.Context, _ string) (*Client, error) {
			return client, nil
		},
		getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
			return authCode, nil
		},
		deleteAuthorizationCodeFunc: func(_ context.Context, _ string) error {
			return nil
		},
		saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
			return errors.New(testDBError)
		},
	}
	server, _ := NewServer(ServerConfig{}, storage)

	_, err := server.Token(ctx, TokenRequest{
		GrantType:    "authorization_code",
		Code:         "valid-code",
		RedirectURI:  testRedirectURI,
		ClientID:     testClientID,
		ClientSecret: testSecret,
	})

	if err == nil {
		t.Error("expected error for save refresh token failure")
	}
}

func TestIsScopeSubset(t *testing.T) {
	tests := []struct {
		requested string
		granted   string
		want      bool
	}{
		{"read", "read write", true},
		{"read write", "read write", true},
		{"", "read", true},
		{"read write admin", "read write", false},
		{"admin", "read", false},
		{"read", "", false},
	}
	for _, tt := range tests {
		if got := isScopeSubset(tt.requested, tt.granted); got != tt.want {
			t.Errorf("isScopeSubset(%q, %q) = %v, want %v", tt.requested, tt.granted, got, tt.want)
		}
	}
}

func TestRefreshTokenScopeEscalationRejected(t *testing.T) {
	// RFC 6749 section 6: a refresh request may narrow scope but never
	// exceed the originally granted one.
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		Active:       true,
	}
	refreshToken := &RefreshToken{
		Token:     "valid-token",
		ClientID:  testClientID,
		UserID:    testServerUserID,
		Scope:     testScopeRead,
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}

	storage := &mockStorage{
		getClientFunc: func(_ context.Context, _ string) (*Client, error) {
			return client, nil
		},
		getRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
			return refreshToken, nil
		},
		consumeRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
			return refreshToken, nil
		},
		saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
			return nil
		},
	}
	server, _ := NewServer(ServerConfig{}, storage)

	_, err := server.Token(ctx, TokenRequest{
		GrantType:    "refresh_token",
		RefreshToken: "valid-token",
		ClientID:     testClientID,
		ClientSecret: testSecret,
		Scope:        testScopeRead + " admin",
	})
	if err == nil {
		t.Fatal("expected scope escalation to be rejected")
	}

	// Same-scope refresh still succeeds.
	resp, err := server.Token(ctx, TokenRequest{
		GrantType:    "refresh_token",
		RefreshToken: "valid-token",
		ClientID:     testClientID,
		ClientSecret: testSecret,
		Scope:        testScopeRead,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Scope != testScopeRead {
		t.Errorf("expected scope %q, got %q", testScopeRead, resp.Scope)
	}
}

func TestConsumeStorageFailureMapsToServerError(t *testing.T) {
	// A storage outage during rotation must surface as 500 server_error
	// (retryable) rather than 400 invalid_request, so spec-compliant
	// clients keep their still-valid refresh token and retry.
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		Active:       true,
	}
	refreshToken := &RefreshToken{
		Token:     "valid-token",
		ClientID:  testClientID,
		UserID:    testServerUserID,
		Scope:     testScopeRead,
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}

	newServerWithConsume := func(consumeErr error) *Server {
		storage := &mockStorage{
			getClientFunc: func(_ context.Context, _ string) (*Client, error) {
				return client, nil
			},
			getRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
				return refreshToken, nil
			},
			consumeRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
				return nil, consumeErr
			},
		}
		server, _ := NewServer(ServerConfig{Issuer: "http://localhost:8080"}, storage)
		return server
	}

	post := func(server *Server) *httptest.ResponseRecorder {
		form := "grant_type=refresh_token&refresh_token=valid-token&client_id=" + testClientID + "&client_secret=" + testSecret
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/token", strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		return w
	}

	t.Run("storage outage returns 500 server_error", func(t *testing.T) {
		w := post(newServerWithConsume(errors.New("connection refused")))
		if w.Code != http.StatusInternalServerError {
			t.Errorf("expected 500, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("consumed token returns 400 invalid grant", func(t *testing.T) {
		w := post(newServerWithConsume(ErrNotFound))
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestRefreshTokenRotationConsumeFailureFailsGrant(t *testing.T) {
	// Rotation is a containment mechanism: when the old token cannot be
	// invalidated, the grant must fail rather than leave two live tokens.
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		Active:       true,
	}
	refreshToken := &RefreshToken{
		Token:      "valid-token",
		ClientID:   testClientID,
		UserID:     testServerUserID,
		UserClaims: map[string]any{"role": "admin"},
		Scope:      testScopeRead,
		ExpiresAt:  time.Now().Add(24 * time.Hour),
	}

	storage := &mockStorage{
		getClientFunc: func(_ context.Context, _ string) (*Client, error) {
			return client, nil
		},
		getRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
			return refreshToken, nil
		},
		consumeRefreshTokenFunc: func(_ context.Context, _ string) (*RefreshToken, error) {
			return nil, errors.New(testDBError)
		},
		saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
			return nil
		},
	}
	server, _ := NewServer(ServerConfig{}, storage)

	_, err := server.Token(ctx, TokenRequest{
		GrantType:    "refresh_token",
		RefreshToken: "valid-token",
		ClientID:     testClientID,
		ClientSecret: testSecret,
	})
	if err == nil {
		t.Fatal("expected grant to fail when rotation consume fails")
	}
}

func TestHandleRegisterEndpointStorageError(t *testing.T) {
	storage := &mockStorage{
		createClientFunc: func(_ context.Context, _ *Client) error {
			return errors.New(testDBError)
		},
	}
	server, _ := NewServer(ServerConfig{
		Issuer: "http://localhost:8080",
		DCR:    DCRConfig{Enabled: true},
	}, storage)

	body := testDCRRequestBody
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Storage errors are returned as 400 (invalid_request) in this implementation
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
}

func TestGenerateTokensSaveError(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	authCode := &AuthorizationCode{
		Code:        "valid-code",
		ClientID:    testClientID,
		RedirectURI: testRedirectURI,
		UserID:      testServerUserID,
		Scope:       testScopeRead,
		ExpiresAt:   time.Now().Add(time.Hour),
	}
	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		RedirectURIs: []string{testRedirectURI},
		Active:       true,
	}

	storage := &mockStorage{
		getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
			return authCode, nil
		},
		getClientFunc: func(_ context.Context, _ string) (*Client, error) {
			return client, nil
		},
		deleteAuthorizationCodeFunc: func(_ context.Context, _ string) error {
			return nil
		},
		saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
			return fmt.Errorf("database unavailable")
		},
	}
	server, _ := NewServer(ServerConfig{}, storage)

	_, err := server.Token(ctx, TokenRequest{
		GrantType:    "authorization_code",
		Code:         "valid-code",
		RedirectURI:  testRedirectURI,
		ClientID:     testClientID,
		ClientSecret: testSecret,
	})

	if err == nil {
		t.Error("expected error when SaveRefreshToken fails")
	}
	if !strings.Contains(err.Error(), "saving refresh token") {
		t.Errorf("expected 'saving refresh token' in error, got: %v", err)
	}
}

func TestValidatePKCEPlainRejected(t *testing.T) {
	ctx := context.Background()
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)

	codeVerifier := "plain-code-verifier-123456"
	codeChallenge := codeVerifier // plain method uses verifier directly

	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		RedirectURIs: []string{testRedirectURI},
		Active:       true,
		RequirePKCE:  true,
	}

	storage := &mockStorage{
		getClientFunc: func(_ context.Context, _ string) (*Client, error) {
			return client, nil
		},
		saveAuthorizationCodeFunc: func(_ context.Context, _ *AuthorizationCode) error {
			return nil
		},
	}
	server, _ := NewServer(ServerConfig{}, storage)

	// Authorize with plain PKCE is rejected: OAuth 2.1 supports only S256.
	_, err := server.Authorize(ctx, AuthorizationRequest{
		ResponseType:        "code",
		ClientID:            testClientID,
		RedirectURI:         testRedirectURI,
		Scope:               testScopeRead,
		CodeChallenge:       codeChallenge,
		CodeChallengeMethod: "plain",
	}, testServerUserID, nil)
	if err == nil {
		t.Fatal("expected error for plain code_challenge_method, got nil")
	}
	if !strings.Contains(err.Error(), "S256") {
		t.Errorf("expected error to mention S256, got: %v", err)
	}
}

func TestGenerateAccessToken_JWT(t *testing.T) {
	signingKey := []byte("test-signing-key-at-least-32-bytes-long")
	issuer := "https://oauth.example.com"

	storage := &mockStorage{
		saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
			return nil
		},
	}

	server, err := NewServer(ServerConfig{
		Issuer:         issuer,
		SigningKey:     signingKey,
		AccessTokenTTL: time.Hour,
	}, storage)
	if err != nil {
		t.Fatalf(errCreateServer, err)
	}

	t.Run("generates valid JWT", func(t *testing.T) {
		client := &Client{ClientID: "test-client"}
		userClaims := map[string]any{
			"email": "user@example.com",
			"realm_access": map[string]any{
				"roles": []any{"admin", "user"},
			},
		}

		resp, err := server.generateTokens(context.Background(), client, testServerUserID, userClaims, "openid profile")
		if err != nil {
			t.Fatalf("failed to generate tokens: %v", err)
		}

		// Parse the JWT without verification first to see the claims
		token, err := jwt.Parse(resp.AccessToken, func(_ *jwt.Token) (any, error) {
			return signingKey, nil
		})
		if err != nil {
			t.Fatalf("failed to parse JWT: %v", err)
		}

		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			t.Fatal("invalid claims type")
		}

		// Verify standard claims
		if claims["iss"] != issuer {
			t.Errorf("expected issuer %q, got %q", issuer, claims["iss"])
		}
		if claims["sub"] != testServerUserID {
			t.Errorf("expected sub 'user-123', got %q", claims["sub"])
		}
		if claims["aud"] != issuer {
			t.Errorf("expected aud %q, got %q", issuer, claims["aud"])
		}
		if claims["client_id"] != "test-client" {
			t.Errorf("expected client_id 'test-client', got %q", claims["client_id"])
		}
		if claims["scope"] != "openid profile" {
			t.Errorf("expected scope 'openid profile', got %q", claims["scope"])
		}

		// Verify user claims are nested
		nestedClaims, ok := claims["claims"].(map[string]any)
		if !ok {
			t.Fatal("expected nested claims")
		}
		if nestedClaims["email"] != "user@example.com" {
			t.Errorf("expected email in nested claims")
		}
	})
}

func TestGenerateAccessToken_JWT_Verification(t *testing.T) {
	signingKey := []byte("test-signing-key-at-least-32-bytes-long")

	storage := &mockStorage{
		saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
			return nil
		},
	}

	server, err := NewServer(ServerConfig{
		Issuer:         "https://oauth.example.com",
		SigningKey:     signingKey,
		AccessTokenTTL: time.Hour,
	}, storage)
	if err != nil {
		t.Fatalf(errCreateServer, err)
	}

	client := &Client{ClientID: "test-client"}

	resp, err := server.generateTokens(context.Background(), client, "user-456", nil, testScopeRead)
	if err != nil {
		t.Fatalf("failed to generate tokens: %v", err)
	}

	// Verify with correct key
	token, err := jwt.Parse(resp.AccessToken, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return signingKey, nil
	})
	if err != nil {
		t.Fatalf("failed to verify JWT: %v", err)
	}
	if !token.Valid {
		t.Error("token should be valid")
	}

	// Verify with wrong key fails
	wrongKey := []byte("wrong-key-at-least-32-bytes-long")
	_, err = jwt.Parse(resp.AccessToken, func(_ *jwt.Token) (any, error) {
		return wrongKey, nil
	})
	if err == nil {
		t.Error("expected verification to fail with wrong key")
	}
}

func TestGenerateAccessToken_NoSigningKey(t *testing.T) {
	storage := &mockStorage{
		saveRefreshTokenFunc: func(_ context.Context, _ *RefreshToken) error {
			return nil
		},
	}

	// Server without signing key - should generate opaque tokens
	server, err := NewServer(ServerConfig{
		Issuer:         "https://oauth.example.com",
		AccessTokenTTL: time.Hour,
	}, storage)
	if err != nil {
		t.Fatalf(errCreateServer, err)
	}

	client := &Client{ClientID: "test-client"}
	resp, err := server.generateTokens(context.Background(), client, testServerUserID, nil, testScopeRead)
	if err != nil {
		t.Fatalf("failed to generate tokens: %v", err)
	}

	// Opaque token should not be a JWT (no dots)
	if strings.Count(resp.AccessToken, ".") == 2 {
		// It might still generate something that looks like a JWT by chance,
		// but it won't be parseable
		_, err := jwt.Parse(resp.AccessToken, func(_ *jwt.Token) (any, error) {
			return []byte("any-key"), nil
		})
		// Should fail to parse because it's not a real JWT
		if err == nil {
			t.Log("Warning: opaque token looks like JWT but should fail validation")
		}
	}

	// Token should not be empty
	if resp.AccessToken == "" {
		t.Error("expected non-empty access token")
	}
}

func TestServerSigningKey(t *testing.T) {
	signingKey := []byte("test-signing-key-at-least-32-bytes-long")
	storage := &mockStorage{}

	server, err := NewServer(ServerConfig{
		Issuer:     "https://oauth.example.com",
		SigningKey: signingKey,
	}, storage)
	if err != nil {
		t.Fatalf(errCreateServer, err)
	}

	if !bytes.Equal(server.SigningKey(), signingKey) {
		t.Error("SigningKey() should return the configured signing key")
	}

	if server.Issuer() != "https://oauth.example.com" {
		t.Error("Issuer() should return the configured issuer")
	}
}

// captureSlog redirects slog.Default() at LevelInfo into a buffer for the
// duration of the test and restores the previous default on cleanup. Tests
// using it cannot run in parallel because slog.Default() is process-global.
func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	handler := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	prev := slog.Default()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestTokenEndpoint_LogsSuccess(t *testing.T) {
	const secretValue = "super-secret-value"
	const codeValue = "auth-code-secret-value"
	hashedSecret, _ := bcrypt.GenerateFromPassword([]byte(secretValue), bcrypt.MinCost)
	client := &Client{
		ClientID:     testClientID,
		ClientSecret: string(hashedSecret),
		RedirectURIs: []string{testRedirectURI},
		Active:       true,
	}
	authCode := &AuthorizationCode{
		Code:        codeValue,
		ClientID:    testClientID,
		UserID:      testServerUserID,
		RedirectURI: testRedirectURI,
		ExpiresAt:   time.Now().Add(10 * time.Minute),
	}
	storage := &mockStorage{
		getClientFunc: func(_ context.Context, _ string) (*Client, error) {
			return client, nil
		},
		getAuthorizationCodeFunc: func(_ context.Context, _ string) (*AuthorizationCode, error) {
			return authCode, nil
		},
	}
	server, err := NewServer(ServerConfig{Issuer: "http://localhost:8080"}, storage)
	if err != nil {
		t.Fatalf(errCreateServer, err)
	}

	buf := captureSlog(t)

	body := fmt.Sprintf("grant_type=authorization_code&code=%s&client_id=%s&client_secret=%s&redirect_uri=%s",
		codeValue, testClientID, secretValue, testRedirectURI)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/token", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Decode the actually-issued tokens so we can assert their values
	// never appear in the log buffer. This proves the contract holds
	// against the real token values, not just the test's input strings.
	var issued TokenResponse
	if jsonErr := json.NewDecoder(w.Body).Decode(&issued); jsonErr != nil {
		t.Fatalf("decode token response: %v", jsonErr)
	}
	if issued.AccessToken == "" || issued.RefreshToken == "" {
		t.Fatalf("expected non-empty access and refresh tokens, got %+v", issued)
	}

	out := buf.String()
	if !strings.Contains(out, `level=INFO`) {
		t.Errorf("expected INFO level entry, got: %s", out)
	}
	if !strings.Contains(out, "oauth: token grant issued") {
		t.Errorf("expected success message in log, got: %s", out)
	}
	if !strings.Contains(out, "grant_type=authorization_code") {
		t.Errorf("expected grant_type field, got: %s", out)
	}
	if !strings.Contains(out, "client_id="+testClientID) {
		t.Errorf("expected client_id field, got: %s", out)
	}
	if !strings.Contains(out, "credential_source=form") {
		t.Errorf("expected credential_source=form, got: %s", out)
	}
	if !strings.Contains(out, "has_refresh_token=true") {
		t.Errorf("expected has_refresh_token=true on success, got: %s", out)
	}
	if !strings.Contains(out, "duration_ms=") {
		t.Errorf("expected duration_ms field, got: %s", out)
	}
	// Redaction contract: neither the inbound credentials nor the
	// outbound tokens may appear in log output.
	if strings.Contains(out, secretValue) {
		t.Errorf("client secret value MUST NOT appear in logs, got: %s", out)
	}
	// Future-proofing: the success log path currently emits no code-related
	// field, so this assertion is a guard rail. If anyone later adds a
	// has_code or code-derived field to the success log, this test must
	// be updated to keep the redaction contract explicit.
	if strings.Contains(out, codeValue) {
		t.Errorf("authorization code value MUST NOT appear in logs, got: %s", out)
	}
	if strings.Contains(out, issued.AccessToken) {
		t.Errorf("issued access token value MUST NOT appear in logs")
	}
	if strings.Contains(out, issued.RefreshToken) {
		t.Errorf("issued refresh token value MUST NOT appear in logs")
	}
}

func TestTokenEndpoint_LogsRejection(t *testing.T) {
	const secretValue = "super-secret-value"
	storage := &mockStorage{}
	server, err := NewServer(ServerConfig{Issuer: "http://localhost:8080"}, storage)
	if err != nil {
		t.Fatalf(errCreateServer, err)
	}

	buf := captureSlog(t)

	// Unsupported grant_type -> Token() returns error -> WARN log.
	body := "grant_type=password&client_id=" + testClientID + "&client_secret=" + secretValue
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/token", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	out := buf.String()
	if !strings.Contains(out, `level=WARN`) {
		t.Errorf("expected WARN level entry, got: %s", out)
	}
	if !strings.Contains(out, "oauth: token grant rejected") {
		t.Errorf("expected rejection message in log, got: %s", out)
	}
	if !strings.Contains(out, "grant_type=password") {
		t.Errorf("expected grant_type=password in log, got: %s", out)
	}
	if !strings.Contains(out, "has_client_secret=true") {
		t.Errorf("expected has_client_secret=true presence boolean, got: %s", out)
	}
	if !strings.Contains(out, "error=") {
		t.Errorf("expected error reason in log, got: %s", out)
	}
	if !strings.Contains(out, "duration_ms=") {
		t.Errorf("expected duration_ms field on rejection, got: %s", out)
	}
	if strings.Contains(out, secretValue) {
		t.Errorf("client secret value MUST NOT appear in logs, got: %s", out)
	}
}

func TestTokenEndpoint_LogsRejectionBasicAuth(t *testing.T) {
	const secretValue = "basic-secret-value"
	storage := &mockStorage{}
	server, err := NewServer(ServerConfig{Issuer: "http://localhost:8080"}, storage)
	if err != nil {
		t.Fatalf(errCreateServer, err)
	}

	buf := captureSlog(t)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/token", strings.NewReader("grant_type=password"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(testClientID, secretValue)
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	out := buf.String()
	if !strings.Contains(out, "oauth: token grant rejected") {
		t.Errorf("expected rejection message in log, got: %s", out)
	}
	if !strings.Contains(out, "credential_source=basic") {
		t.Errorf("expected credential_source=basic when using HTTP Basic auth, got: %s", out)
	}
	if !strings.Contains(out, "has_client_secret=true") {
		t.Errorf("expected has_client_secret=true when Basic auth supplies a credential, got: %s", out)
	}
	if !strings.Contains(out, "client_id="+testClientID) {
		t.Errorf("expected client_id from Basic auth username, got: %s", out)
	}
	if strings.Contains(out, secretValue) {
		t.Errorf("client secret from Basic auth MUST NOT appear in logs, got: %s", out)
	}
}

func TestTokenEndpoint_LogsParseFormFailure(t *testing.T) {
	storage := &mockStorage{}
	server, err := NewServer(ServerConfig{Issuer: "http://localhost:8080"}, storage)
	if err != nil {
		t.Fatalf(errCreateServer, err)
	}

	buf := captureSlog(t)

	// Malformed percent-encoding causes r.ParseForm() to fail.
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/oauth/token", strings.NewReader("grant_type=%ZZ"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	out := buf.String()
	if !strings.Contains(out, `level=WARN`) {
		t.Errorf("expected WARN level entry, got: %s", out)
	}
	if !strings.Contains(out, "oauth: token endpoint parse form failed") {
		t.Errorf("expected parse-form failure log, got: %s", out)
	}
	if !strings.Contains(out, "error=") {
		t.Errorf("expected error reason field on parse-form failure, got: %s", out)
	}
}
