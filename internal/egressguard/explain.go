package egressguard

import (
	"context"
	"net/netip"
	"strings"
)

// Verdict is what the rules say of one host (#3525).
type Verdict struct {
	// Host is what was asked about, and Address what it leads to: the first
	// permitted address, or the first refused one when none is permitted.
	Host    string
	Address string
	Refused bool
	// Class is the rule that refuses it, one of the Class* constants.
	Class string
	// Range is the range of the rule that holds the address, empty for a name
	// refused as it is written.
	Range string
}

// Explain applies the rules of every fetch without an allow list to host, a
// name or a literal address, and connects to nothing. A name leads where the
// guard's own resolver says. The error is the resolver's.
//
// It names the range that refuses an address, which no refused fetch does, so
// its answer is for administrators only.
func Explain(ctx context.Context, host string) (Verdict, error) {
	g, err := New(nil)
	if err != nil {
		return Verdict{}, err
	}
	return g.explain(ctx, host)
}

func (g *Guard) explain(ctx context.Context, host string) (Verdict, error) {
	out := Verdict{Host: host}
	if hostnameBlocked(host) {
		out.Refused, out.Class = true, ClassInternalHostname
		return out, nil
	}
	addrs, err := addressesOf(ctx, host, g.lookup)
	if err != nil {
		return out, err
	}
	for _, a := range addrs {
		ok, why := g.permitted(a)
		if ok {
			return Verdict{Host: host, Address: a.Unmap().String()}, nil
		}
		if out.Refused {
			continue
		}
		if why.class == ClassLinkLocal && a.Unmap().IsMulticast() {
			why.class = ClassMulticast // 224.0.0.1 is both, and is listed under multicast
		}
		out.Refused, out.Class, out.Address = true, why.class, a.Unmap().String()
		out.Range = rangeOf(why.class, a)
	}
	return out, nil
}

// Rule is one reason an address is refused, with what it covers.
type Rule struct {
	Class string
	// Ranges are the address ranges, and Names the names, * for any label.
	Ranges []string
	Names  []string
}

// Rules is what every guard refuses unless an allow list has it, in the order
// Classify asks.
func Rules() []Rule {
	embedded := make([]string, 0, len(embeddedIPv4Prefixes))
	for _, p := range embeddedIPv4Prefixes {
		embedded = append(embedded, p.String())
	}
	return []Rule{
		{Class: ClassLoopback, Ranges: []string{"127.0.0.0/8", "::1/128"}},
		{Class: ClassPrivate, Ranges: []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}},
		{Class: ClassCGNAT, Ranges: []string{cgnatPrefix.String()}},
		{Class: ClassLinkLocal, Ranges: []string{"169.254.0.0/16", "fe80::/10"}},
		{Class: ClassMulticast, Ranges: []string{"224.0.0.0/4", "ff00::/8"}},
		{Class: ClassUnspecified, Ranges: []string{"0.0.0.0/32", "::/128"}},
		{Class: ClassEmbeddedIPv4, Ranges: embedded},
		{Class: ClassInternalHostname, Names: internalNames()},
	}
}

func internalNames() []string {
	out := []string{"localhost"}
	for _, s := range blockedHostnameSuffixes {
		if s != ".svc.cluster.local" { // inside .cluster.local
			out = append(out, "*"+s)
		}
	}
	return out
}

// rangeOf is the range of class that holds a, "" when it is only the address
// inside a that is refused.
func rangeOf(class string, a netip.Addr) string {
	a = a.Unmap().WithZone("")
	ranges := DeniedRanges()
	if class != ClassDenied {
		ranges = nil
		for _, r := range Rules() {
			if r.Class == class {
				ranges = r.Ranges
			}
		}
	}
	for _, text := range ranges {
		if p, err := netip.ParsePrefix(strings.TrimSpace(text)); err == nil && p.Contains(a) {
			return text
		}
	}
	return ""
}
