package sitehttp

import (
	"context"
	"net/http"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecert"
)

// loopbackResolver answers every name with a loopback address, so no check
// connects anywhere.
type loopbackResolver struct{}

func (loopbackResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
}

// certMem keeps checks in memory beside the fixture's store.
type certMem struct {
	*memStore
	mu    sync.Mutex
	certs map[string]*site.Certificate
}

func (c *certMem) Certificates(_ context.Context, hosts []string) (map[string]*site.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]*site.Certificate{}
	for _, h := range hosts {
		if v, ok := c.certs[h]; ok {
			cp := *v
			out[h] = &cp
		}
	}
	return out, nil
}

func (c *certMem) PutCertificate(_ context.Context, host string, v site.Certificate) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.certs[host] = &v
	return nil
}

func (*certMem) DueCertificates(context.Context, time.Time, int) ([]string, error) { return nil, nil }

func (*certMem) ClaimCertificateWarning(context.Context, string, time.Time, int) (bool, error) {
	return false, nil
}

// Check again on a domain is for whoever may edit its site; it answers the
// check, the site's page shows each domain's certificate, and a second within
// a minute answers the last result (#3114).
func TestPortal_CheckDomainCertificate(t *testing.T) {
	f := newFixture(t)
	f.rt.Certificates = &sitecert.Service{
		Store:   &certMem{memStore: f.store, certs: map[string]*site.Certificate{}},
		Checker: &sitecert.Checker{Resolver: loopbackResolver{}},
	}
	f.statusIs(t, http.StatusCreated, route{http.MethodPost, siteBase + "/domains", map[string]any{"hostname": "www.example.org", "environment": envProd}}, userOwner)
	path := siteBase + "/domains/www.example.org/check"

	got := decodeBody[sitecert.CheckResult](t, f.statusIs(t, http.StatusOK, route{http.MethodPost, path, nil}, userOwner))
	assert.True(t, got.Checked)
	assert.Equal(t, site.CertPrivate, got.Certificate.State)
	assert.Equal(t, []string{"127.0.0.1"}, got.Certificate.Addresses)
	assert.Equal(t, "domains", f.audit.last().Parameters["command"])

	again := decodeBody[sitecert.CheckResult](t, f.statusIs(t, http.StatusOK, route{http.MethodPost, path, nil}, userOwner))
	assert.False(t, again.Checked)
	require.NotNil(t, again.NextCheckAt)

	view := decodeBody[SiteView](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase, nil}, userOwner))
	require.Len(t, view.Domains, 1)
	require.NotNil(t, view.Domains[0].Certificate)
	assert.Equal(t, site.CertPrivate, view.Domains[0].Certificate.State)

	seen := decodeBody[SiteView](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase, nil}, userViewer))
	require.Len(t, seen.Domains, 1)
	assert.Equal(t, site.CertPrivate, seen.Domains[0].Certificate.State, "a viewer sees the state")
	assert.Empty(t, seen.Domains[0].Certificate.Addresses, "and not what the name resolves to")
	f.statusIs(t, http.StatusForbidden, route{http.MethodPost, path, nil}, userViewer)

	f.statusIs(t, http.StatusNotFound, route{http.MethodPost, siteBase + "/domains/none.example.org/check", nil}, userOwner)
	f.statusIs(t, http.StatusForbidden, route{http.MethodPost, path, nil}, userStranger)

	f.rt.Certificates = nil
	f.statusIs(t, http.StatusUnprocessableEntity, route{http.MethodPost, path, nil}, userOwner)
}
