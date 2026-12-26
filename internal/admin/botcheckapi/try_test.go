package botcheckapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type auditLog struct{ events []middleware.AuditEvent }

func (l *auditLog) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

func tryOne(t *testing.T, log *auditLog, body string) (status int, out TryResult, answer string) {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Checks: newChecks(), Author: func(*http.Request) string { return "dana@example.com" }, Trail: adminchange.Trail{Audit: log},
		Secret: func(_ context.Context, name string) (string, error) {
			if name != "stored-key" {
				return "", errors.New("the secret " + name + " may not be used by a bot check")
			}
			return "good-key", nil
		},
		Trier: Trier{
			Trial: (&botcheck.Checker{Key: []byte("0123456789abcdef0123456789abcdef")}).Trial,
			Try: func(_ context.Context, _, secret, token string) (botcheck.Tried, error) {
				switch {
				case secret == "down":
					return botcheck.Tried{}, errors.New("dial tcp 10.0.0.1: refused")
				case secret != "good-key":
					return botcheck.Tried{Codes: []string{"invalid-input-secret"}}, nil
				case token != "from-the-browser":
					return botcheck.Tried{Secret: true, Codes: []string{"invalid-input-response"}}, nil
				}
				return botcheck.Tried{Secret: true, Token: true}, nil
			},
		},
	})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, tryPath, strings.NewReader(body)))
	if w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	}
	return w.Code, out, w.Body.String()
}

func TestTryAProvider(t *testing.T) {
	log := &auditLog{}
	_, got, _ := tryOne(t, log, `{"provider":"turnstile","secret":"wrong-key"}`)
	require.NotNil(t, got.SecretWorks)
	assert.False(t, *got.SecretWorks)
	assert.Equal(t, []string{"invalid-input-secret"}, got.Answered)
	assert.Equal(t, saysNoSecret, got.Says)

	_, got, body := tryOne(t, log, `{"provider":"turnstile","secret_name":"stored-key"}`)
	assert.True(t, *got.SecretWorks)
	assert.Nil(t, got.SiteKeyWorks)
	assert.Equal(t, saysSecretOnly, got.Says, "the try says that the site key was not part of it")
	assert.Empty(t, got.Answered, "what the provider says of a made-up token is not shown")
	assert.NotContains(t, body, "good-key")

	_, got, _ = tryOne(t, log, `{"provider":"hcaptcha","secret_name":"stored-key","token":"from-the-browser"}`)
	assert.True(t, *got.SiteKeyWorks)
	assert.Equal(t, saysBoth, got.Says)
	_, got, _ = tryOne(t, log, `{"provider":"hcaptcha","secret_name":"stored-key","token":"of-another-site-key"}`)
	assert.False(t, *got.SiteKeyWorks)
	assert.Equal(t, saysNoToken, got.Says)

	require.Len(t, log.events, 4)
	raw, err := json.Marshal(map[string]any{"events": log.events})
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "wrong-key", "a key never reaches the audit log")
	assert.NotContains(t, string(raw), "good-key")
}

func TestTryTheProofOfWork(t *testing.T) {
	_, got, _ := tryOne(t, &auditLog{}, `{"provider":"pow"}`)
	require.NotNil(t, got.Challenge)
	assert.Equal(t, botcheck.DefaultDifficulty, got.Challenge.Difficulty)
	assert.NotEmpty(t, got.Challenge.Token)
	assert.Equal(t, saysTrial, got.Says)
}

func TestTryRefuses(t *testing.T) {
	for body, status := range map[string]int{
		`{"provider":"pow","difficulty":99}`:                                           http.StatusBadRequest,
		`{"provider":"recaptcha"}`:                                                     http.StatusBadRequest,
		`{"provider":"turnstile"}`:                                                     http.StatusBadRequest,
		`{"provider":"turnstile","secret_name":"someone-elses"}`:                       http.StatusBadRequest,
		`{"provider":"turnstile","secret":"` + strings.Repeat("k", maxSecret+1) + `"}`: http.StatusBadRequest,
		`not json`: http.StatusBadRequest,
		`{"provider":"turnstile","secret":"down"}`: http.StatusServiceUnavailable,
	} {
		code, _, answer := tryOne(t, &auditLog{}, body)
		assert.Equal(t, status, code, body)
		assert.NotContains(t, answer, "10.0.0.1")
	}
}
