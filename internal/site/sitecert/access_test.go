package sitecert

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// svcStore is the memStore as the site service reads it.
type svcStore struct {
	site.Store
	*memStore
}

func (s svcStore) Domain(ctx context.Context, host string) (*site.Domain, error) {
	return s.memStore.Domain(ctx, host)
}

func (s svcStore) Get(ctx context.Context, id string) (*site.Site, error) {
	return s.memStore.Get(ctx, id)
}

func (s svcStore) Grants(ctx context.Context, id string) ([]site.Grant, error) {
	return s.memStore.Grants(ctx, id)
}

// SiteAccess opens every environment to the viewer.
func (svcStore) SiteAccess(_ context.Context, _, _, email, _ string) (*site.Access, error) {
	return &site.Access{OwnerEmail: "jane@example.com", ByEmail: email == "viewer@example.com"}, nil
}

// A site's domain is checked by whoever may edit the site, an application's
// by an administrator only.
func TestManaged(t *testing.T) {
	ctx := context.Background()
	mem := newMem()
	svc := &sitesvc.Service{Store: svcStore{memStore: mem}}
	d, err := Managed(ctx, svc, sitesvc.Actor{Email: "jane@example.com"}, "WWW.example.org")
	require.NoError(t, err)
	assert.Equal(t, "www.example.org", d.Hostname)
	_, err = Managed(ctx, svc, sitesvc.Actor{Email: "viewer@example.com"}, "www.example.org")
	require.ErrorIs(t, err, site.ErrNotAllowed)
	_, err = Managed(ctx, svc, sitesvc.Actor{Email: "joe@example.com"}, "www.example.org")
	require.ErrorIs(t, err, site.ErrNoDomain, "to someone who can open nothing of its site it is no domain")
	_, err = Managed(ctx, svc, sitesvc.Actor{Email: "jane@example.com"}, "app.example.com")
	require.ErrorIs(t, err, site.ErrNoDomain)
	_, err = Managed(ctx, svc, sitesvc.Actor{Email: "admin@example.com", Admin: true}, "app.example.com")
	require.NoError(t, err)
	_, err = Managed(ctx, svc, sitesvc.Actor{Admin: true}, "none.example.com")
	require.ErrorIs(t, err, site.ErrNoDomain)
	mem.domains["orphan.example.com"] = &site.Domain{Hostname: "orphan.example.com", SiteID: "site_gone"}
	_, err = Managed(ctx, svc, sitesvc.Actor{Admin: true}, "orphan.example.com")
	require.Error(t, err)
}

// Someone who may only see a site reads each certificate without the
// addresses; the stored one is untouched.
func TestDecorateFor(t *testing.T) {
	f := service(t, testNow.Add(90*24*time.Hour))
	s, store := f.svc, f.store
	store.certs["www.example.org"] = &site.Certificate{State: site.CertPrivate, Addresses: []string{"10.0.4.12"}, Expected: []string{"198.51.100.4"}, CheckedAt: testNow}
	list := []site.Domain{{Hostname: "www.example.org"}, {Hostname: "new.example.com"}}
	got := s.DecorateFor(context.Background(), list, false)
	assert.Equal(t, []string{}, got[0].Certificate.Addresses)
	assert.Nil(t, got[0].Certificate.Expected)
	assert.Nil(t, got[1].Certificate)
	assert.Equal(t, []string{"10.0.4.12"}, store.certs["www.example.org"].Addresses)
	got = s.DecorateFor(context.Background(), []site.Domain{{Hostname: "www.example.org"}}, true)
	assert.Equal(t, []string{"10.0.4.12"}, got[0].Certificate.Addresses)
}

// The route-changed hook checks a domain and leaves a site's name alone.
func TestChecking(t *testing.T) {
	f := service(t, testNow.Add(90*24*time.Hour))
	s, store := f.svc, f.store
	var told []string
	inv := s.Checking(func(h string) { told = append(told, h) })
	inv("acme-shop")
	inv("www.example.org")
	assert.Equal(t, []string{"acme-shop", "www.example.org"}, told)
	require.Eventually(t, func() bool {
		c, _ := store.Certificates(context.Background(), []string{"www.example.org"})
		return c["www.example.org"] != nil
	}, 5*time.Second, 10*time.Millisecond)
	c, _ := store.Certificates(context.Background(), []string{"acme-shop"})
	assert.Empty(t, c)
	s.Checking(nil)("")

	var none *Service
	assert.Nil(t, none.Checking(nil))
	none.Run(context.Background(), nil)
}

func (s svcStore) HeldLevel(_ context.Context, _, email string) (string, error) {
	for _, g := range s.grants {
		if site.NormalizeEmail(g.Email) == email {
			return g.Level, nil
		}
	}
	return "", nil
}
