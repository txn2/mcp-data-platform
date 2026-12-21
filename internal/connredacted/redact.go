package connredacted

import (
	"crypto/x509"
	"encoding/pem"
	"maps"
	"time"

	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/googlekey"
)

// keyGoogleIdentity is the non-secret identity read out of a Google key
// file and returned beside the redacted file: which account and which key the
// connection uses, without the key (#2061). Derived on every read, never
// stored.
const keyGoogleIdentity = "google_service_account_identity"

// keyCertNotAfter is when an mTLS client certificate expires, read out of its
// public PEM on every read.
const keyCertNotAfter = "mtls_cert_not_after"

// derivedKeys lists config keys injected by the platform at runtime
// (e.g., elicitation, progress) that should not be exposed in admin API
// responses. mtls_cert_not_after is also here because it is a server-derived
// view of the leaf certificate's NotAfter, not operator config: a PUT must
// never store it and a GET must always recompute it.
var derivedKeys = []string{
	"elicitation", "progress_enabled", keyCertNotAfter, keyGoogleIdentity,
	"self_dispatch", // the platform-admin connection's own; no stored connection may claim it (#2086)
}

// DropDerived removes from a configuration being saved what a read of it adds,
// so a form that was loaded and saved does not store it.
func DropDerived(config map[string]any) {
	for _, key := range derivedKeys {
		delete(config, key)
	}
}

// Redact returns a copy of config with sensitive fields replaced
// by "[REDACTED]" and platform-internal keys removed. Non-sensitive fields are
// copied as-is. Derived metadata that the portal benefits from (the
// mTLS leaf certificate's NotAfter, surfaced as mtls_cert_not_after) is
// computed from the public cert PEM and added to the response so the
// portal can render an expiry badge without re-parsing the cert client-side.
func Redact(config map[string]any) map[string]any {
	if config == nil {
		return nil
	}
	result := make(map[string]any, len(config))
	maps.Copy(result, config)
	for _, key := range sensitiveKeys {
		// An empty value hides nothing and is read as it is, so a field saved
		// before its value is known reads "Not set" (#3016).
		if v, ok := result[key]; ok && v != "" && !connsecretref.NamesStoredSecret(v) {
			result[key] = Placeholder
		}
	}
	for _, key := range nestedKeys {
		if raw, ok := result[key]; ok {
			result[key] = RedactMap(raw)
		}
	}
	// derivedKeys is applied BEFORE recomputing
	// mtls_cert_not_after so a stale persisted value (left over from
	// a pre-fix deployment that round-tripped the field through PUT)
	// is dropped, and only the fresh server-computed value survives
	// to the response. Without this ordering, removing the cert from
	// a connection would leave the stale expiry in place and the
	// portal would falsely report the connection still had a valid
	// cert.
	DropDerived(result)
	if expiry := mtlsCertNotAfter(config); !expiry.IsZero() {
		result[keyCertNotAfter] = expiry.UTC().Format(time.RFC3339)
	}
	if id, ok := googlekey.IdentityOf(config); ok {
		result[keyGoogleIdentity] = id
	}
	return result
}

// mtlsCertNotAfter parses the apigateway connection's leaf
// certificate (when present) and returns its NotAfter timestamp.
// Returns the zero time when no cert is configured or the PEM is
// unparseable; callers MUST treat a zero return as "expiry unknown"
// rather than "expires at the Unix epoch". Not taken from
// pkg/toolkits/apigateway, so the admin API does not import the whole api
// kind for five lines of parsing.
func mtlsCertNotAfter(config map[string]any) time.Time {
	raw, ok := config["mtls_client_cert_pem"].(string)
	if !ok || raw == "" {
		return time.Time{}
	}
	block, _ := pem.Decode([]byte(raw))
	if block == nil || block.Type != "CERTIFICATE" {
		return time.Time{}
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}
	}
	return leaf.NotAfter
}

// RedactMap returns a copy of a map[string]any whose inner
// string values are replaced with Placeholder. Inner names are
// preserved so the admin client can see WHICH headers are configured
// without seeing the secret values. Non-map inputs round-trip unchanged.
func RedactMap(raw any) any {
	switch v := raw.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, val := range v {
			if _, isStr := val.(string); isStr && !connsecretref.NamesStoredSecret(val) {
				out[k] = Placeholder
			} else {
				out[k] = val
			}
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(v))
		for k, val := range v {
			if connsecretref.NamesStoredSecret(val) {
				out[k] = val
			} else {
				out[k] = Placeholder
			}
		}
		return out
	}
	return raw
}
