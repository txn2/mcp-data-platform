package connredacted

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/upstreamauth/googlekey"
)

func TestRedact(t *testing.T) {
	t.Run("redacts sensitive keys", func(t *testing.T) {
		config := map[string]any{
			"host":              "trino.local",
			"password":          "secret123",
			"secret_access_key": "AKIA...",
			"api_key":           "key123",
		}

		redacted := Redact(config)
		assert.Equal(t, "trino.local", redacted["host"])
		assert.Equal(t, "[REDACTED]", redacted["password"])
		assert.Equal(t, "[REDACTED]", redacted["secret_access_key"])
		assert.Equal(t, "[REDACTED]", redacted["api_key"])
	})

	t.Run("nil config returns nil", func(t *testing.T) {
		assert.Nil(t, Redact(nil))
	})

	// #3016: an empty value hides nothing, so a client secret saved before
	// the client is registered reads empty ("Not set"); a reference to a
	// stored secret reads as written.
	t.Run("empty and reference values read as they are", func(t *testing.T) {
		redacted := Redact(map[string]any{
			"oauth_client_secret": "",
			"password":            "{{secret:db-pw}}",
		})
		assert.Equal(t, "", redacted["oauth_client_secret"])
		assert.Equal(t, "{{secret:db-pw}}", redacted["password"])
	})

	t.Run("does not modify original", func(t *testing.T) {
		config := map[string]any{"password": "secret"}
		_ = Redact(config)
		assert.Equal(t, "secret", config["password"])
	})

	t.Run("removes platform-internal keys", func(t *testing.T) {
		config := map[string]any{
			"host":             "trino.local",
			"elicitation":      map[string]any{"enabled": true},
			"progress_enabled": true,
		}

		redacted := Redact(config)
		assert.Equal(t, "trino.local", redacted["host"])
		_, hasElicitation := redacted["elicitation"]
		assert.False(t, hasElicitation, "elicitation should be removed")
		_, hasProgress := redacted["progress_enabled"]
		assert.False(t, hasProgress, "progress_enabled should be removed")
	})
}

// Redact shows a reference in a map[string]string too.
func TestRedactShowsReferencesInStringMaps(t *testing.T) {
	out := Redact(map[string]any{"static_headers": map[string]string{"A": "{{secret:x}}", "B": "v"}})
	headers, _ := out["static_headers"].(map[string]any)
	assert.Equal(t, "{{secret:x}}", headers["A"])
	assert.Equal(t, Placeholder, headers["B"])
}

func TestRedact_StaticHeaders(t *testing.T) {
	t.Run("redacts inner values, keeps names", func(t *testing.T) {
		config := map[string]any{
			"static_headers": map[string]any{
				"X-Goog-User-Project": "real-secret",
				"X-Tag":               "ops",
			},
		}
		redacted := Redact(config)
		inner, ok := redacted["static_headers"].(map[string]any)
		require.True(t, ok, "static_headers must remain a map post-redaction")
		assert.Equal(t, "[REDACTED]", inner["X-Goog-User-Project"])
		assert.Equal(t, "[REDACTED]", inner["X-Tag"])
	})

	t.Run("accepts map[string]string from in-memory configs", func(t *testing.T) {
		config := map[string]any{
			"static_headers": map[string]string{"X-Subscription": "sub-key"},
		}
		redacted := Redact(config)
		inner, ok := redacted["static_headers"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "[REDACTED]", inner["X-Subscription"])
	})
}

// TestRedact_MTLSExpirySurfaced verifies that GET
// responses include the leaf certificate's NotAfter as
// mtls_cert_not_after (RFC3339, UTC) so the portal can render an
// expiry badge without re-parsing the PEM client-side. The
// expectation: when a connection carries a valid mtls_client_cert_pem,
// the redacted output gains the expiry field; without a cert, no
// such field appears.
func TestRedact_MTLSExpirySurfaced(t *testing.T) {
	certPEM := mintTestLeaf(t, time.Now().Add(60*24*time.Hour))
	got := Redact(map[string]any{
		"mtls_client_cert_pem": certPEM,
		"mtls_client_key_pem":  "anything-here-because-it-gets-redacted",
	})
	assert.Equal(t, "[REDACTED]", got["mtls_client_key_pem"], "private key must be redacted")
	raw, ok := got["mtls_cert_not_after"].(string)
	require.True(t, ok, "expiry field must be added as a string")
	parsed, err := time.Parse(time.RFC3339, raw)
	require.NoError(t, err)
	assert.True(t, parsed.After(time.Now()))
	// No cert: no expiry field.
	noCert := Redact(map[string]any{"base_url": "https://x"})
	_, present := noCert["mtls_cert_not_after"]
	assert.False(t, present, "no expiry field without a cert")
	// Garbage cert: no expiry field (zero time is filtered).
	garbage := Redact(map[string]any{"mtls_client_cert_pem": "not pem"})
	_, present = garbage["mtls_cert_not_after"]
	assert.False(t, present, "unparseable cert must not surface a zero-time expiry")
}

// TestRedact_MTLSExpiryIsServerDerivedNotPersisted is
// the regression guard for the PUT round-trip bug. The UI loads
// mtls_cert_not_after from a GET response, includes it in the next
// PUT body, and the server must NOT persist it: the field is a
// server-derived view of the leaf cert, not operator config. The
// two checks below capture the two failure modes the bug had:
//
//  1. setConnectionInstance is expected to strip the field from
//     req.Config before persistence, but the unit-level invariant
//     we can assert here is that Redact filters any
//     stale value from the stored config on GET. A stale value
//     (left over from a pre-fix deployment that persisted the field
//     via PUT) plus a removed cert would otherwise let the portal
//     falsely report the connection still had a valid cert.
//  2. With no cert configured, no expiry field appears in the
//     response even if the underlying config map carries a stale
//     value.
func TestRedact_MTLSExpiryIsServerDerivedNotPersisted(t *testing.T) {
	// (1) Stale persisted value + cert removed: response must omit
	// the expiry field rather than echoing the stale string.
	stale := Redact(map[string]any{
		"base_url":            "https://x",
		"mtls_cert_not_after": "2020-01-01T00:00:00Z",
	})
	_, present := stale["mtls_cert_not_after"]
	assert.False(t, present, "stale persisted expiry must be filtered when no cert is present")

	// (2) Stale persisted value + fresh cert: response must carry
	// the freshly computed value, not the stale one.
	freshCert := mintTestLeaf(t, time.Now().Add(120*24*time.Hour))
	mixed := Redact(map[string]any{
		"mtls_client_cert_pem": freshCert,
		"mtls_cert_not_after":  "2020-01-01T00:00:00Z",
	})
	raw, ok := mixed["mtls_cert_not_after"].(string)
	require.True(t, ok, "fresh cert must repopulate the expiry field")
	got, err := time.Parse(time.RFC3339, raw)
	require.NoError(t, err)
	assert.True(t, got.After(time.Now().Add(60*24*time.Hour)),
		"recomputed expiry must reflect the actual leaf NotAfter, not the stale stored value")
}

// TestRedact_GoogleKeyIdentity is #2061's read: the key file
// is redacted like every secret, and the account, project and key id it names
// are returned beside it so an administrator can tell which key a connection
// uses. The identity is derived on every read: a stored copy is dropped.
func TestRedact_GoogleKeyIdentity(t *testing.T) {
	file := `{"type":"service_account","project_id":"acme-analytics","private_key_id":"k1",` +
		`"private_key":"-----BEGIN PRIVATE KEY-----\nMIIB\n-----END PRIVATE KEY-----\n",` +
		`"client_email":"reporting@acme-analytics.iam.gserviceaccount.com","token_uri":"https://oauth2.googleapis.com/token"}`
	got := Redact(map[string]any{"google_service_account_json": file})
	assert.Equal(t, "[REDACTED]", got["google_service_account_json"])
	id, ok := got[keyGoogleIdentity].(googlekey.Identity)
	require.True(t, ok, "the identity is returned beside the redacted file")
	assert.Equal(t, googlekey.Identity{
		ClientEmail: "reporting@acme-analytics.iam.gserviceaccount.com", ProjectID: "acme-analytics", PrivateKeyID: "k1",
	}, id)
	encoded, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "PRIVATE KEY")

	stale := Redact(map[string]any{keyGoogleIdentity: map[string]any{"client_email": "old@example.com"}})
	_, present := stale[keyGoogleIdentity]
	assert.False(t, present, "a stored identity is not operator config")
}

// mintTestLeaf creates a throwaway self-signed cert
// for the redaction test.
func mintTestLeaf(t *testing.T, notAfter time.Time) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "redaction-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}
