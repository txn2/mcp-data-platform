package upstreamauth

import (
	"crypto/tls"

	"github.com/txn2/mcp-data-platform/internal/apigwtls"
)

// tlsMaterial is this connection's TLS material as the validator and the
// transport builder take it. auth_mode=mtls makes the client certificate the
// credential, so the pair is required there and optional under a layered mode.
func (c Config) tlsMaterial() apigwtls.Material {
	return apigwtls.Material{
		ClientCertPEM:      c.MTLSClientCertPEM,
		ClientKeyPEM:       c.MTLSClientKeyPEM,
		CABundlePEM:        c.TLSCABundlePEM,
		ClientPairRequired: c.AuthMode == AuthModeMTLS,
		ErrPrefix:          prefixOr(c.ErrPrefix),
	}
}

// ValidateTLSMaterial enforces the per-connection mTLS and CA-trust rules, so
// a misconfiguration is refused at admin write time rather than on the first
// outbound call.
func (c Config) ValidateTLSMaterial() error {
	return apigwtls.Validate(c.tlsMaterial())
}

// BuildTLSConfig returns the *tls.Config this connection's transport presents,
// or nil when it carries neither a client keypair nor a CA bundle.
func (c Config) BuildTLSConfig() (*tls.Config, error) {
	return apigwtls.Build(c.tlsMaterial())
}
