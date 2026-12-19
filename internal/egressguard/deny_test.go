package egressguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// deny puts cidrs in force for the test.
func deny(t *testing.T, cidrs ...string) {
	t.Helper()
	require.NoError(t, Configure(Config{DenyCIDRs: cidrs}))
	t.Cleanup(func() { require.NoError(t, Configure(Config{})) })
}

func TestConfigure_AnEntryThatDoesNotParseIsNamed(t *testing.T) {
	deny(t, "203.0.113.0/24")
	for _, bad := range []string{"203.0.113.0", "203.0.113.0/33", "office", "", "::ffff:0:0/90", "fe80::1%eth0/64"} {
		c := Config{DenyCIDRs: []string{"198.51.100.0/24", bad}}
		for _, err := range []error{c.Validate(), Configure(c)} {
			require.Error(t, err, bad)
			assert.Contains(t, err.Error(), "egress.deny_cidrs")
			assert.Contains(t, err.Error(), `"`+bad+`"`)
		}
	}
	assert.Equal(t, []string{"203.0.113.0/24"}, DeniedRanges(), "the list in force is left as it was")
}

func TestDeniedRanges(t *testing.T) {
	assert.Equal(t, []string{}, DeniedRanges(), "none is an empty list, never null")
	deny(t, " 203.0.113.9/24 ", "::ffff:198.51.100.64/122", "2001:db8:40::/48")
	assert.Equal(t, []string{"203.0.113.0/24", "198.51.100.64/26", "2001:db8:40::/48"}, DeniedRanges())
	deny(t, "::ffff:0:0/96")
	assert.Equal(t, []string{"0.0.0.0/0"}, DeniedRanges(), "the whole IPv4-mapped range is every IPv4 address")
	assert.True(t, Denied(netip.MustParseAddr("93.184.216.34")))
}

func TestDenied(t *testing.T) {
	assert.False(t, Denied(netip.MustParseAddr("203.0.113.7")), "nothing is listed")
	deny(t, "203.0.113.0/24", "2001:db8:40::/48")
	for addr, want := range map[string]bool{
		"203.0.113.7":             true,
		"::ffff:203.0.113.7":      true, // IPv4-mapped
		"64:ff9b::cb00:7107":      true, // NAT64
		"64:ff9b:1::cb00:7107":    true, // local-use NAT64, a /96 of it
		"64:ff9b:1:cb00:71:700::": true, // local-use NAT64, the /48 layout
		"2002:cb00:7107::1":       true, // 6to4
		"::cb00:7107":             true, // IPv4-compatible
		"2001:db8:40::1":          true,
		"2001:db8:40::1%eth0":     true, // a zone does not take an address out of a range
		"203.0.114.7":             false,
		"64:ff9b::cb00:7207":      false,
		"2002:cb00:7207::1":       false,
		"2001:db8:41::1":          false,
		"2606:2800::cb00:7107":    false, // an ordinary address that happens to end so
	} {
		assert.Equal(t, want, Denied(netip.MustParseAddr(addr)), addr)
	}
}

// A zone takes no address out of the ranges the guard always refuses either.
func TestClassify_AZonedAddress(t *testing.T) {
	assert.Equal(t, ClassEmbeddedIPv4, Classify(netip.MustParseAddr("64:ff9b::a9fe:a9fe%eth0")))
}

// resolvingTo is a guard whose every name resolves to addrs and whose dials
// are recorded, never made.
func resolvingTo(t *testing.T, allow []string, dialed *[]string, addrs ...string) *Guard {
	t.Helper()
	g, err := New(allow)
	require.NoError(t, err)
	g.lookup = func(context.Context, string) ([]netip.Addr, error) {
		out := make([]netip.Addr, 0, len(addrs))
		for _, a := range addrs {
			out = append(out, netip.MustParseAddr(a))
		}
		return out, nil
	}
	g.dialIP = func(_ context.Context, _ string, a netip.AddrPort) (net.Conn, error) {
		*dialed = append(*dialed, a.Addr().String())
		c, _ := net.Pipe()
		return c, nil
	}
	return g
}

func TestGuard_TheDenyListWins(t *testing.T) {
	var dialed []string
	// Built before the list is in force: it is read at the dial.
	g := resolvingTo(t, []string{"203.0.113.0/24", "10.0.0.0/8"}, &dialed, "203.0.113.7")
	internal := resolvingTo(t, []string{"10.0.0.0/8"}, &dialed, "10.1.2.3")
	mixed := resolvingTo(t, nil, &dialed, "203.0.113.7", "93.184.216.34")
	deny(t, "203.0.113.0/24", "10.1.0.0/16")

	for host, guard := range map[string]*Guard{"files.example.com": g, "db.internal": internal} {
		_, err := guard.DialContext(t.Context(), "tcp", host+":443")
		var blocked *BlockedError
		require.ErrorAs(t, err, &blocked, host)
		assert.Equal(t, ClassDenied, blocked.Class)
		assert.Equal(t, "refusing to connect to "+host+": address range refused by this deployment", err.Error())
		for _, leak := range []string{"203.0.113", "10.1", "/24", "/16", "allow"} {
			assert.NotContains(t, err.Error(), leak, "the refusal names no range and no remedy")
		}
	}
	assert.Empty(t, dialed, "nothing connects")

	conn, err := mixed.DialContext(t.Context(), "tcp", "files.example.com:443")
	require.NoError(t, err)
	_ = conn.Close()
	assert.Equal(t, []string{"93.184.216.34"}, dialed, "only the address that is not listed is dialed")
}

// A redirect is dialed through the same guard, so one into a listed range is
// refused however the first address was admitted.
func TestGuard_ARedirectIntoAListedRange(t *testing.T) {
	srv := httptest.NewServer(http.RedirectHandler("http://203.0.113.7/next", http.StatusFound))
	defer srv.Close()
	deny(t, "203.0.113.0/24")
	g, err := New([]string{"127.0.0.0/8", "203.0.113.0/24"})
	require.NoError(t, err)
	var blocked *BlockedError
	require.ErrorAs(t, get(t, &http.Client{Transport: g.Transport()}, srv.URL), &blocked)
	assert.Equal(t, ClassDenied, blocked.Class)
}

func TestLive_ReadsTheDenyList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	rt := Live(func() []string { return []string{"127.0.0.0/8"} }, "sites.identity.allow_private_cidrs")
	require.NoError(t, get(t, &http.Client{Transport: rt}, srv.URL))
	deny(t, "127.0.0.0/8")
	if c, ok := rt.(*liveTransport).rt.(*http.Transport); ok {
		c.CloseIdleConnections()
	}
	var blocked *BlockedError
	require.ErrorAs(t, get(t, &http.Client{Transport: rt}, srv.URL), &blocked)
	assert.Equal(t, ClassDenied, blocked.Class)
}

// Being refused never makes a host internal: an API connection whose base host
// were counted so would dial its additional hosts past the guard.
func TestInternalVia_ADeniedHostIsNotInternal(t *testing.T) {
	deny(t, "203.0.113.0/24", "10.9.0.0/16")
	to := func(addrs ...string) func(context.Context, string) ([]netip.Addr, error) {
		return func(context.Context, string) ([]netip.Addr, error) {
			out := make([]netip.Addr, 0, len(addrs))
			for _, a := range addrs {
				out = append(out, netip.MustParseAddr(a))
			}
			return out, nil
		}
	}
	failing := func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	for _, tc := range []struct {
		host   string
		lookup func(context.Context, string) ([]netip.Addr, error)
		want   bool
	}{
		{"api.example.com", to("203.0.113.9"), false},
		{"203.0.113.9", failing, false},
		{"10.9.0.1", failing, false},
		{"[10.9.0.1]", failing, false},
		{"api.internal", to("10.9.0.1"), false},
		{"api.example.com", to("10.8.0.1", "10.9.0.1"), false},
		{"api.internal", to("10.8.0.1"), true},
		{"api.internal", failing, true},
		{"10.8.0.1", failing, true},
	} {
		assert.Equal(t, tc.want, internalVia(t.Context(), tc.host, tc.lookup), tc.host)
	}
}

func TestRefuseDenied(t *testing.T) {
	a := netip.MustParseAddr("203.0.113.7")
	require.NoError(t, RefuseDenied("shop.example.com", a))
	deny(t, "203.0.113.0/24")
	err := RefuseDenied("shop.example.com", a)
	var blocked *BlockedError
	require.ErrorAs(t, err, &blocked)
	assert.Equal(t, ClassDenied, blocked.Class)
	assert.False(t, strings.Contains(err.Error(), "203.0.113"))
}
