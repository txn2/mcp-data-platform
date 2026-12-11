package connoauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/oauth2"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// The values the stored secrets of these tests hold, and the connection
// they are allowed to.
const (
	fillConnection = "crm"
	fillClientID   = "id-from-store-7d1c"
	fillSecret     = "s3cr3t+/=from store"
)

// installSecrets installs a source answering two stored secrets for
// fillConnection and refusing everything else, naming the secret and the
// connection as the real store does. Tests using it do not run in parallel:
// the source is the process's.
func installSecrets(t *testing.T) {
	t.Helper()
	prev := secretref.SetConnectionSource(func(_ context.Context, name, connection string) (string, error) {
		if connection != fillConnection {
			return "", fmt.Errorf("secret %q is not allowed to connection %q", name, connection)
		}
		switch name {
		case "crm-client-id":
			return fillClientID, nil
		case "crm-client-secret":
			return fillSecret, nil
		}
		return "", fmt.Errorf("secret %q does not exist", name)
	})
	t.Cleanup(func() { secretref.SetConnectionSource(prev) })
}

func refConfig(tokenURL string) Config {
	return Config{
		TokenURL:     tokenURL,
		ClientID:     "{{secret:crm-client-id}}",
		ClientSecret: "{{secret:crm-client-secret}}",
		SecretsFor:   fillConnection,
	}
}

func TestFillClient(t *testing.T) {
	installSecrets(t)
	ctx := context.Background()

	id, secret, err := FillClient(ctx, "", "plain-id", "plain-secret")
	if err != nil || id != "plain-id" || secret != "plain-secret" {
		t.Fatalf("a value naming no secret is returned as it is: %q %q %v", id, secret, err)
	}
	id, secret, err = FillClient(ctx, fillConnection, "{{secret:crm-client-id}}", "{{secret:crm-client-secret}}")
	if err != nil || id != fillClientID || secret != fillSecret {
		t.Fatalf("filled = %q %q %v", id, secret, err)
	}
	if _, _, err := FillClient(ctx, "", "{{secret:crm-client-id}}", ""); err == nil || !strings.Contains(err.Error(), "not known") {
		t.Fatalf("no connection to fill for must refuse, got %v", err)
	}
	_, _, err = FillClient(ctx, "other", "{{secret:crm-client-id}}", "")
	if err == nil || !strings.Contains(err.Error(), ConfigKeyClientID) || !strings.Contains(err.Error(), "crm-client-id") {
		t.Fatalf("a secret the connection may not use is refused by name, got %v", err)
	}
	_, _, err = FillClient(ctx, fillConnection, "x", "{{secret:missing}}")
	if err == nil || !strings.Contains(err.Error(), ConfigKeyClientSecret) {
		t.Fatalf("a missing secret names the field, got %v", err)
	}
}

// TestExchange_FillsStoredSecrets: the token request carries the stored
// values, under either auth style, and the Config keeps the references.
func TestExchange_FillsStoredSecrets(t *testing.T) {
	installSecrets(t)
	for _, style := range []string{"header", "params"} {
		t.Run(style, func(t *testing.T) {
			idp := newFakeIDP(t, func(w http.ResponseWriter, r *http.Request) {
				form := readForm(r)
				id, secret := form.Get("client_id"), form.Get("client_secret")
				if style == "header" {
					var ok bool
					if id, secret, ok = r.BasicAuth(); !ok {
						t.Error("expected Basic auth")
					}
				}
				if id != fillClientID || secret != fillSecret {
					t.Errorf("sent %q:%q, want the stored values", id, secret)
				}
				writeTokenJSON(w, map[string]any{"access_token": "at", "expires_in": 60})
			})
			cfg := refConfig(idp.tokenURL())
			if style == "params" {
				cfg.EndpointAuthStyle = oauth2.AuthStyleInParams
			}
			res, err := Exchange(context.Background(), ExchangeInput{Config: cfg, Code: "c", CodeVerifier: "v", RedirectURI: "https://p/cb"})
			if err != nil || res.AccessToken != "at" {
				t.Fatalf("Exchange = %+v, %v", res, err)
			}
			if cfg.ClientSecret != "{{secret:crm-client-secret}}" {
				t.Fatal("the caller's Config must keep the reference")
			}
		})
	}
}

// TestExchange_RefusalNeverRepeatsTheSecrets: an identity provider echoing
// both values, as written, JSON-escaped and URL-escaped, gets them replaced
// in the returned error.
func TestExchange_RefusalNeverRepeatsTheSecrets(t *testing.T) {
	installSecrets(t)
	idp := newFakeIDP(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprintf(w, `{"error":"invalid_client","error_description":"client %s with secret %s (%s) rejected"}`,
			fillClientID, strings.ReplaceAll(fillSecret, "/", `\/`), url.QueryEscape(fillSecret))
	})
	_, err := Exchange(context.Background(), ExchangeInput{Config: refConfig(idp.tokenURL()), Code: "c", CodeVerifier: "v", RedirectURI: "https://p/cb"})
	if err == nil {
		t.Fatal("expected the refusal")
	}
	assertNoSecret(t, err.Error())
	if !strings.Contains(err.Error(), "invalid_client") {
		t.Fatalf("the refusal's own words stay: %v", err)
	}
}

func TestRefresh_FillsAndRedacts(t *testing.T) {
	installSecrets(t)
	var refuse atomic.Bool
	idp := newFakeIDP(t, func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := r.BasicAuth()
		if id != fillClientID || secret != fillSecret {
			t.Errorf("refresh sent %q:%q", id, secret)
		}
		if refuse.Load() {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintf(w, `{"error":"invalid_grant","error_description":"bad %s"}`, fillSecret)
			return
		}
		writeTokenJSON(w, map[string]any{"access_token": "at2", "expires_in": 60})
	})
	res, err := Refresh(context.Background(), RefreshInput{Config: refConfig(idp.tokenURL()), RefreshToken: "rt"})
	if err != nil || res.AccessToken != "at2" {
		t.Fatalf("Refresh = %+v, %v", res, err)
	}
	refuse.Store(true)
	_, err = Refresh(context.Background(), RefreshInput{Config: refConfig(idp.tokenURL()), RefreshToken: "rt"})
	if err == nil {
		t.Fatal("expected the refusal")
	}
	assertNoSecret(t, err.Error())
	if got := idpErrorCodeOf(err); got != "invalid_grant" {
		t.Fatalf("the classified code survives the redaction: %q", got)
	}
}

// TestFill_UnknownTargetSendsNothing: a Config naming a stored secret with
// no connection to fill it for is refused before any request.
func TestFill_UnknownTargetSendsNothing(t *testing.T) {
	installSecrets(t)
	var hits atomic.Int32
	idp := newFakeIDP(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		writeTokenJSON(w, map[string]any{"access_token": "at"})
	})
	cfg := refConfig(idp.tokenURL())
	cfg.SecretsFor = ""
	if _, err := Exchange(context.Background(), ExchangeInput{Config: cfg, Code: "c", CodeVerifier: "v", RedirectURI: "https://p/cb"}); err == nil {
		t.Fatal("exchange must refuse")
	}
	if _, err := Refresh(context.Background(), RefreshInput{Config: cfg, RefreshToken: "rt"}); err == nil {
		t.Fatal("refresh must refuse")
	}
	if hits.Load() != 0 {
		t.Fatalf("the identity provider was asked %d times", hits.Load())
	}
}

func TestRedacted(t *testing.T) {
	if redacted(context.Background(), nil) != nil {
		t.Fatal("nil stays nil")
	}
	plain := errors.New("x")
	if !errors.Is(redacted(context.Background(), plain), plain) {
		t.Fatal("no Redactor leaves the error as it is")
	}
	ctx, r := secretref.WithRedactor(context.Background())
	r.Add("n", "value")
	err := redacted(ctx, fmt.Errorf("wrap: %w", plain))
	if strings.Contains(err.Error(), "value") || !errors.Is(err, plain) {
		t.Fatalf("redacted = %v", err)
	}
}

func assertNoSecret(t *testing.T, s string) {
	t.Helper()
	for _, v := range []string{fillClientID, fillSecret, url.QueryEscape(fillSecret), url.PathEscape(fillSecret), strings.ReplaceAll(fillSecret, "/", `\/`)} {
		if strings.Contains(s, v) {
			t.Fatalf("%q carries %q", s, v)
		}
	}
}
