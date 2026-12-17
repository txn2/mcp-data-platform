//go:build integration

package sitestore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// A domain's certificate check is recorded, read back, due again after the
// cutoff, warned about once per notice and expiry, and removed with the
// domain (#3114).
func TestRealDB_DomainCertificates(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := New(db)
	st := realSite(ctx, t, s, "certs")
	require.NoError(t, s.AddDomain(ctx, &site.Domain{Hostname: "shop.example.com", SiteID: st.ID, Environment: realProd, CreatedBy: realOwner}))
	require.NoError(t, s.AddDomain(ctx, &site.Domain{Hostname: "new.example.com", SiteID: st.ID, Environment: realProd, CreatedBy: realOwner}))

	due, err := s.DueCertificates(ctx, time.Now(), 10)
	require.NoError(t, err)
	assert.Equal(t, []string{"new.example.com", "shop.example.com"}, due, "never checked is due")

	checked := time.Now().UTC().Truncate(time.Second)
	notAfter := checked.Add(10 * 24 * time.Hour)
	require.NoError(t, s.PutCertificate(ctx, "shop.example.com", site.Certificate{
		State: site.CertExpiring, Issuer: "Let's Encrypt (R11)", NotAfter: &notAfter,
		Addresses: []string{"203.0.113.9"}, Expected: []string{"198.51.100.4"}, CheckedAt: checked, RequestedAt: &checked,
	}))
	require.NoError(t, s.PutCertificate(ctx, "gone.example.com", site.Certificate{State: site.CertNotServed, CheckedAt: checked}),
		"a domain removed meanwhile records nothing")

	got, err := s.Certificates(ctx, []string{"shop.example.com", "new.example.com", "gone.example.com"})
	require.NoError(t, err)
	require.Len(t, got, 1)
	c := got["shop.example.com"]
	assert.Equal(t, "Let's Encrypt (R11)", c.Issuer)
	assert.True(t, notAfter.Equal(*c.NotAfter))
	assert.Equal(t, []string{"203.0.113.9"}, c.Addresses)
	assert.Equal(t, []string{"198.51.100.4"}, c.Expected)
	assert.NotNil(t, c.RequestedAt)

	due, err = s.DueCertificates(ctx, checked.Add(-time.Hour), 10)
	require.NoError(t, err)
	assert.Equal(t, []string{"new.example.com"}, due, "checked after the cutoff is not due")

	ok, err := s.ClaimCertificateWarning(ctx, "shop.example.com", notAfter, site.CertWarnDays)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = s.ClaimCertificateWarning(ctx, "shop.example.com", notAfter, site.CertWarnDays)
	require.NoError(t, err)
	assert.False(t, ok, "a notice is sent once")
	ok, err = s.ClaimCertificateWarning(ctx, "shop.example.com", notAfter, site.CertLastWarnDays)
	require.NoError(t, err)
	assert.True(t, ok, "the second notice follows the first")

	// A schedule check keeps the time someone asked, and a renewed
	// certificate is owed its notices again.
	renewed := notAfter.Add(80 * 24 * time.Hour)
	require.NoError(t, s.PutCertificate(ctx, "shop.example.com", site.Certificate{State: site.CertIssued, NotAfter: &renewed, CheckedAt: checked}))
	got, err = s.Certificates(ctx, []string{"shop.example.com"})
	require.NoError(t, err)
	assert.NotNil(t, got["shop.example.com"].RequestedAt)
	assert.Equal(t, []string{}, got["shop.example.com"].Addresses)
	ok, err = s.ClaimCertificateWarning(ctx, "shop.example.com", renewed, site.CertWarnDays)
	require.NoError(t, err)
	assert.True(t, ok)

	empty, err := s.Certificates(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, empty)

	require.NoError(t, s.RemoveDomain(ctx, "shop.example.com"))
	got, err = s.Certificates(ctx, []string{"shop.example.com"})
	require.NoError(t, err)
	assert.Empty(t, got, "removed with the domain")
}
