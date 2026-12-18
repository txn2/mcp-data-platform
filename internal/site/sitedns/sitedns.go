// Package sitedns fills the administrator's DNS instructions in for a domain
// (#3136): its placeholders, the Domain addresses (#3137), and the prompt for
// a DNS provider's assistant.
package sitedns

import (
	"net/netip"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// The placeholders an administrator's DNS instructions take (#3136), filled
// in for the domain being added.
const (
	PlaceholderDomain   = "{{domain}}"
	PlaceholderZone     = "{{zone}}"
	PlaceholderName     = "{{name}}"
	PlaceholderWWW      = "{{www}}"
	PlaceholderAddress4 = "{{address4}}"
	PlaceholderAddress6 = "{{address6}}"
)

// Guide is the administrator's DNS instructions filled in for one
// hostname (#3136): the instructions in Markdown, and a prompt that asks a DNS
// provider's assistant to make exactly that change. Both are empty when no
// instructions are saved, and the prompt is empty until the hostname is valid.
type Guide struct {
	Instructions string `json:"dns_instructions,omitempty" example:"In the DNS for **example.org**, create an A record named shop."`
	Prompt       string `json:"dns_prompt,omitempty" example:"Please change the DNS for the zone example.org..."`
}

// DNSNames is what a hostname's placeholders are filled with.
type DNSNames struct {
	Domain, Zone, Name, WWW string
}

// NamesFor is what hostname fills the placeholders with, and whether it is a
// valid hostname. An invalid one, or none, fills them with plain words, so
// the instructions read as they did before the placeholders: nothing the
// person typed lands in the text until it is a hostname, which holds only
// letters, digits, dots and hyphens and so needs no escaping in Markdown.
func NamesFor(hostname string) (DNSNames, bool) {
	host := site.NormalizeHost(hostname)
	if host == "" || site.ValidateHostname(host) != nil || !strings.Contains(host, ".") {
		return DNSNames{Domain: "the domain you add", Zone: "your domain", Name: "the name", WWW: "www.the domain you add"}, false
	}
	zone, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		zone = host
	}
	name := "@"
	if host != zone {
		name = strings.TrimSuffix(host, "."+zone)
	}
	return DNSNames{Domain: host, Zone: zone, Name: name, WWW: "www." + host}, true
}

// Fill is text with its placeholders filled in for hostname and the
// deployment's Domain addresses (#3137), and the prompt built from it. Text
// with no placeholders is returned as it is. The prompt repeats the filled
// text and adds only the domain and the zone, so it never names a record the
// administrator did not write.
func Fill(text, hostname string, addresses []string) Guide {
	if strings.TrimSpace(text) == "" {
		return Guide{}
	}
	n, ok := NamesFor(hostname)
	v4, v6 := firstAddresses(addresses)
	filled := strings.NewReplacer(
		PlaceholderDomain, n.Domain, PlaceholderZone, n.Zone, PlaceholderName, n.Name, PlaceholderWWW, n.WWW,
		PlaceholderAddress4, v4, PlaceholderAddress6, v6,
	).Replace(text)
	out := Guide{Instructions: filled}
	if ok {
		out.Prompt = dnsPrompt(n, filled)
	}
	return out
}

// firstAddresses is the first IPv4 and the first IPv6 address saved, each a
// note saying none is saved when there is none.
func firstAddresses(addresses []string) (v4, v6 string) {
	v4, v6 = "(no IPv4 address saved)", "(no IPv6 address saved)"
	found4, found6 := false, false
	for _, s := range addresses {
		a, err := netip.ParseAddr(strings.TrimSpace(s))
		if err != nil {
			continue
		}
		a = a.Unmap()
		switch {
		case a.Is4() && !found4:
			v4, found4 = a.String(), true
		case a.Is6() && !found6:
			v6, found6 = a.String(), true
		}
	}
	return v4, v6
}

// dnsPrompt is plain text for a DNS provider's assistant: the change, the
// records it must not touch, and what to report back.
func dnsPrompt(n DNSNames, filled string) string {
	return strings.Join([]string{
		"Please change the DNS for the zone " + n.Zone + " so that " + n.Domain + " is served by our website host. ",
		"Make exactly the changes in the instructions below, for the record name " + n.Name + " in that zone.\n\n",
		"- Before creating a record, delete any other A, AAAA or CNAME record named " + n.Name + " that the instructions do not list.\n",
		"- Leave MX and TXT records as they are.\n",
		"- If the zone has CAA records, make sure they allow the certificate authority the instructions name, or tell me which authorities they allow.\n",
		"- When you are done, list each record you created, changed or deleted.\n\n",
		"Instructions from our website host:\n\n",
		filled,
	}, "")
}

// Managers is what a site's managers and administrators read of DNS beside a
// list of domains: the instructions with no domain named, each domain's own
// while its certificate is not served yet, and the Domain addresses. All are
// absent when no instructions are saved.
type Managers struct {
	DNSInstructions string           `json:"dns_instructions,omitempty"`
	DomainDNS       map[string]Guide `json:"domain_dns,omitempty"`
	DomainAddresses []string         `json:"domain_addresses,omitempty"`
}

// ForManagers fills Managers through fill, the deployment's instructions
// filled in for a hostname. A domain whose certificate is issued or expiring
// is served already and gets none; domains carry their certificates
// (sitecert's Decorate), and one never checked gets them.
func ForManagers(fill func(hostname string) Guide, addresses []string, domains []site.Domain) Managers {
	out := Managers{DNSInstructions: fill("").Instructions, DomainAddresses: append([]string{}, addresses...)}
	if out.DNSInstructions == "" {
		return out
	}
	out.DomainDNS = map[string]Guide{}
	for _, d := range domains {
		if c := d.Certificate; c != nil && (c.State == site.CertIssued || c.State == site.CertExpiring) {
			continue
		}
		out.DomainDNS[d.Hostname] = fill(d.Hostname)
	}
	return out
}
