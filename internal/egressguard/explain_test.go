package egressguard

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every range the page lists is one the guard refuses for that reason.
func TestRulesAreWhatClassifyRefuses(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Rules() {
		seen[r.Class] = true
		for _, text := range r.Ranges {
			p := netip.MustParsePrefix(text)
			want := r.Class
			a := p.Addr()
			switch text {
			case "::/96": // its first two addresses have reasons of their own
				a = netip.MustParseAddr("::a00:1")
			case "224.0.0.0/4": // as its first 256 have
				a = netip.MustParseAddr("224.0.1.1")
			}
			assert.Equal(t, want, Classify(a), text)
		}
		for _, name := range r.Names {
			if name[0] == '*' {
				name = "db" + name[1:]
			}
			assert.True(t, hostnameBlocked(name), name)
		}
	}
	for _, c := range []string{ClassLoopback, ClassPrivate, ClassLinkLocal, ClassMulticast, ClassUnspecified, ClassCGNAT, ClassEmbeddedIPv4, ClassInternalHostname} {
		assert.True(t, seen[c], c)
	}
}

// The names are listed once each: what is inside another one is left out.
func TestRulesNameEveryInternalName(t *testing.T) {
	rules := Rules()
	names := rules[len(rules)-1].Names
	assert.Equal(t, "localhost", names[0])
	assert.Len(t, names, len(blockedHostnameSuffixes))
	assert.Contains(t, names, "*.cluster.local")
	assert.NotContains(t, names, "*.svc.cluster.local")
}

func TestExplain(t *testing.T) {
	require.NoError(t, Configure(Config{DenyCIDRs: []string{"203.0.113.0/24"}}))
	t.Cleanup(func() { require.NoError(t, Configure(Config{})) })
	g, err := New(nil)
	require.NoError(t, err)
	names := map[string][]netip.Addr{
		"intranet.example.com": {netip.MustParseAddr("10.4.0.9")},
		"www.example.org":      {netip.MustParseAddr("10.4.0.9"), netip.MustParseAddr("93.184.215.14")},
	}
	g.lookup = func(_ context.Context, host string) ([]netip.Addr, error) { return names[host], nil }
	cases := map[string]Verdict{
		"203.0.113.24":         {Address: "203.0.113.24", Refused: true, Class: ClassDenied, Range: "203.0.113.0/24"},
		"169.254.169.254":      {Address: "169.254.169.254", Refused: true, Class: ClassLinkLocal, Range: "169.254.0.0/16"},
		"intranet.example.com": {Address: "10.4.0.9", Refused: true, Class: ClassPrivate, Range: "10.0.0.0/8"},
		"224.0.0.1":            {Address: "224.0.0.1", Refused: true, Class: ClassMulticast, Range: "224.0.0.0/4"},
		"db.cluster.local":     {Refused: true, Class: ClassInternalHostname},
		// A fetch dials the address it may, so the name is not refused.
		"www.example.org": {Address: "93.184.215.14"},
	}
	for host, want := range cases {
		want.Host = host
		got, err := g.explain(t.Context(), host)
		require.NoError(t, err)
		assert.Equal(t, want, got, host)
	}
}
