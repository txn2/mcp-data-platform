package sitetool

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecert"
)

// privateResolver answers every name with a private address, so no check
// connects anywhere.
type privateResolver struct{}

func (privateResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("10.0.4.12")}, nil
}

// certStore keeps checks in memory.
type certStore struct {
	*memStore
	mu    sync.Mutex
	certs map[string]*site.Certificate
}

func (c *certStore) Certificates(_ context.Context, hosts []string) (map[string]*site.Certificate, error) {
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

func (c *certStore) PutCertificate(_ context.Context, host string, v site.Certificate) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.certs[host] = &v
	return nil
}

func (*certStore) DueCertificates(context.Context, time.Time, int) ([]string, error) {
	return nil, nil
}

func (*certStore) ClaimCertificateWarning(context.Context, string, time.Time, int) (bool, error) {
	return false, nil
}

// domains with hostname checks that domain's certificate again for someone
// who may manage it, once a minute, and the list shows each domain's state
// (#3114).
func TestDomainsChecksACertificateAgain(t *testing.T) {
	f := newFixture()
	f.tool.Certificates = &sitecert.Service{
		Store:   &certStore{memStore: f.store, certs: map[string]*site.Certificate{}},
		Checker: &sitecert.Checker{Resolver: privateResolver{}},
	}
	f.tool.Routing = nil
	call(t, f, admin(), Input{Command: CmdCreate, Name: siteName})
	call(t, f, admin(), Input{Command: CmdAddDomain, Hostname: testHost, Site: siteName, Environment: "prod"})

	got := call(t, f, admin(), Input{Command: CmdDomains, Hostname: testHost})
	assert.Equal(t, true, got["checked"])
	cert, _ := got["certificate"].(map[string]any)
	assert.Equal(t, site.CertPrivate, cert["state"])
	assert.Equal(t, []any{"10.0.4.12"}, cert["addresses"])

	again := call(t, f, admin(), Input{Command: CmdDomains, Hostname: testHost})
	assert.Equal(t, false, again["checked"], "a second check within a minute answers the last")
	assert.NotEmpty(t, again["next_check_at"])

	list := call(t, f, admin(), Input{Command: CmdDomains})
	domains, _ := list["domains"].([]any)
	require.Len(t, domains, 1)
	listed, _ := domains[0].(map[string]any)["certificate"].(map[string]any)
	assert.Equal(t, site.CertPrivate, listed["state"])

	outsider := ctxAs("outsider@example.com", false, "")
	msg := refusal(t, f, outsider, Input{Command: CmdDomains, Hostname: testHost})
	assert.NotEmpty(t, msg, "someone who cannot edit the site cannot ask for a check")

	assert.Empty(t, call(t, f, outsider, Input{Command: CmdDomains})["domains"], "nor is told of a domain of a site they cannot open")

	call(t, f, admin(), Input{Command: CmdGrant, Site: siteName, Email: "vi@client.example", Level: site.LevelView})
	theirs := call(t, f, ctxAs("vi@client.example", false, ""), Input{Command: CmdDomains})
	seen, _ := theirs["domains"].([]any)
	require.Len(t, seen, 1)
	first, _ := seen[0].(map[string]any)
	assert.Nil(t, first["certificate"], "what the name resolves to is not shown to someone who cannot edit the site")

	f.store.domains["app.example.com"] = &site.Domain{Hostname: "app.example.com", ApplicationID: "app_1"}
	store, ok := f.tool.Certificates.Store.(*certStore)
	require.True(t, ok)
	store.certs["app.example.com"] = &site.Certificate{State: site.CertPrivate, Addresses: []string{"10.0.4.12"}}
	theirs = call(t, f, outsider, Input{Command: CmdDomains})
	rows, _ := theirs["domains"].([]any)
	for _, d := range rows {
		row, _ := d.(map[string]any)
		assert.Nil(t, row["certificate"])
	}
}
