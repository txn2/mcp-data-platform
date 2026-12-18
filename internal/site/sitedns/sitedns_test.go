package sitedns

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site"
)

const dnsText = "In the DNS for **{{zone}}**, create these records for **{{domain}}**:\n\n" +
	"| Type | Name | Value |\n|---|---|---|\n| A | {{name}} | {{address4}} |\n| AAAA | {{name}} | {{address6}} |\n\n" +
	"Also want {{www}}?"

func TestNamesFor(t *testing.T) {
	for _, tc := range []struct{ in, domain, zone, name string }{
		{"shop.example.org", "shop.example.org", "example.org", "shop"},
		{"Example.ORG.", "example.org", "example.org", "@"},
		{"a.b.example.co.uk", "a.b.example.co.uk", "example.co.uk", "a.b"},
		{"shop.example.org:443", "shop.example.org", "example.org", "shop"},
	} {
		n, ok := NamesFor(tc.in)
		assert.True(t, ok, tc.in)
		assert.Equal(t, DNSNames{Domain: tc.domain, Zone: tc.zone, Name: tc.name, WWW: "www." + tc.domain}, n, tc.in)
	}
	for _, bad := range []string{"", "shop", "shop.acme", "<b>x</b>.example.org", "*.example.org", "198.51.100.4", "a b.example.org"} {
		n, ok := NamesFor(bad)
		if bad == "shop.acme" {
			// A name under an unlisted suffix is still a hostname: its zone is itself.
			assert.True(t, ok)
			continue
		}
		assert.False(t, ok, bad)
		assert.Equal(t, "the domain you add", n.Domain, bad)
	}
}

func TestFill(t *testing.T) {
	addrs := []string{"bad", "2001:db8::20", "198.51.100.20", "198.51.100.21"}
	g := Fill(dnsText, "shop.example.org", addrs)
	assert.Contains(t, g.Instructions, "In the DNS for **example.org**, create these records for **shop.example.org**")
	assert.Contains(t, g.Instructions, "| A | shop | 198.51.100.20 |")
	assert.Contains(t, g.Instructions, "| AAAA | shop | 2001:db8::20 |")
	assert.Contains(t, g.Instructions, "Also want www.shop.example.org?")
	assert.NotContains(t, g.Instructions, "{{")
	assert.Contains(t, g.Prompt, "the zone example.org")
	assert.Contains(t, g.Prompt, "record named shop")
	assert.Contains(t, g.Prompt, "Leave MX and TXT records as they are")
	assert.Contains(t, g.Prompt, "CAA")
	assert.True(t, strings.HasSuffix(g.Prompt, g.Instructions), "the prompt repeats the filled text and invents no record")

	bare := Fill(dnsText, "example.org", addrs)
	assert.Contains(t, bare.Instructions, "| A | @ | 198.51.100.20 |")

	// Not a hostname yet: plain words, nothing typed in the text, no prompt.
	typing := Fill(dnsText, "<img src=x>.example", nil)
	assert.Contains(t, typing.Instructions, "In the DNS for **your domain**, create these records for **the domain you add**")
	assert.Contains(t, typing.Instructions, "(no IPv4 address saved)")
	assert.Contains(t, typing.Instructions, "(no IPv6 address saved)")
	assert.NotContains(t, typing.Instructions, "<img")
	assert.Empty(t, typing.Prompt)

	// Saved text with no placeholders is as it was (#3045).
	plain := "For www.example.com, create a CNAME to edge.example.net."
	assert.Equal(t, plain, Fill(plain, "shop.example.org", addrs).Instructions)
	// No instructions: nothing, not even a prompt.
	assert.Equal(t, Guide{}, Fill("  ", "shop.example.org", addrs))
}

func TestForManagers(t *testing.T) {
	fill := func(text string) func(string) Guide {
		return func(h string) Guide { return Fill(text, h, []string{"198.51.100.20"}) }
	}
	domains := []site.Domain{
		{Hostname: "new.example.org"},
		{Hostname: "shop.example.org", Certificate: &site.Certificate{State: site.CertNotServed}},
		{Hostname: "www.example.org", Certificate: &site.Certificate{State: site.CertIssued}},
		{Hostname: "old.example.org", Certificate: &site.Certificate{State: site.CertExpiring}},
		{Hostname: "gone.example.org", Certificate: &site.Certificate{State: site.CertExpired}},
	}
	got := ForManagers(fill("A {{name}} in {{zone}} to {{address4}}"), []string{"198.51.100.20"}, domains)
	assert.Equal(t, "A the name in your domain to 198.51.100.20", got.DNSInstructions, "no domain: plain words")
	assert.Equal(t, []string{"198.51.100.20"}, got.DomainAddresses)
	assert.Equal(t, []string{"gone.example.org", "new.example.org", "shop.example.org"}, sortedKeys(got.DomainDNS), "issued and expiring are served already")
	assert.Equal(t, "A shop in example.org to 198.51.100.20", got.DomainDNS["shop.example.org"].Instructions)
	assert.NotEmpty(t, got.DomainDNS["shop.example.org"].Prompt)

	none := ForManagers(fill(""), nil, domains)
	assert.Empty(t, none.DNSInstructions)
	assert.Nil(t, none.DomainDNS, "no instructions saved: nothing per domain")
	assert.Equal(t, []string{}, none.DomainAddresses)
}

func sortedKeys(m map[string]Guide) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
