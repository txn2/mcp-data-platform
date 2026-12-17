package siteaddr

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// The administrators' list carries each domain's certificate (#3114).
func TestListCarriesTheCertificate(t *testing.T) {
	cert := &site.Certificate{State: site.CertIssued, Issuer: "Let's Encrypt (R11)"}
	out := List([]site.Domain{{Hostname: "shop.example.com", SiteID: "s1", Site: "acme-shop", Certificate: cert}, {Hostname: "new.example.com", SiteID: "s1"}}, nil, "")
	require.Len(t, out.Addresses, 2)
	assert.Nil(t, out.Addresses[0].Certificate, "new.example.com waits for its first check")
	assert.Same(t, cert, out.Addresses[1].Certificate)
}
