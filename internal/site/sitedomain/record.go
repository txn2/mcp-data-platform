package sitedomain

import (
	"net/netip"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitedns"
)

// Record is one DNS record a domain needs (#3397).
type Record struct {
	Type  string `json:"type" enums:"A,AAAA,CNAME" example:"CNAME"`
	Name  string `json:"name" example:"stores"`
	Value string `json:"value" example:"edge.example.net"`
	// Zone is the domain whose DNS the record is created in.
	Zone string `json:"zone" example:"example.com"`
}

// Records are the DNS records host needs. A name below its zone points at
// target, the name an administrator saved; the zone itself cannot, and points
// at the saved addresses, as every name does without a target. None when
// neither is saved.
func Records(host, target string, addresses []string) []Record {
	out := []Record{}
	names, ok := sitedns.NamesFor(host)
	if !ok {
		return out
	}
	if names.Name != apex && target != "" {
		return append(out, Record{Type: "CNAME", Name: names.Name, Value: target, Zone: names.Zone})
	}
	for _, a := range addresses {
		ip, err := netip.ParseAddr(strings.TrimSpace(a))
		if err != nil {
			continue
		}
		kind := "AAAA"
		if ip.Unmap().Is4() {
			kind = "A"
		}
		out = append(out, Record{Type: kind, Name: names.Name, Value: ip.Unmap().String(), Zone: names.Zone})
	}
	return out
}

// apex is how a DNS provider names the zone itself.
const apex = "@"

// HostOf is the domain in what a person typed or pasted: a name, or a web
// address with its scheme, port and path.
func HostOf(text string) string {
	text = strings.TrimSpace(text)
	if strings.Contains(text, "://") {
		if u, err := url.Parse(text); err == nil && u.Hostname() != "" {
			return site.NormalizeHost(u.Hostname())
		}
	}
	host, _, _ := strings.Cut(text, "/")
	return site.NormalizeHost(host)
}
