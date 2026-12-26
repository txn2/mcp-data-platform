// Package refusedlist is every address the platform refuses to connect to, for
// the page that lists them (#3525).
package refusedlist

import (
	"math"
	"net/netip"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

// Range is a range of addresses and how many it has.
type Range struct {
	Range string `json:"range" example:"203.0.113.0/24"`
	// Addresses is how many it has, absent for more than 4,294,967,296.
	Addresses int64 `json:"addresses,omitempty" example:"256"`
}

// Rule is one reason the platform refuses an address by itself.
type Rule struct {
	Reason string   `json:"reason" enums:"loopback,private,cgnat,link_local,multicast,unspecified,embedded_ipv4,internal_hostname" example:"private"`
	Ranges []Range  `json:"ranges"`
	Names  []string `json:"names"`
}

// Lists is every address refused.
type Lists struct {
	// Denied is what egress.deny_cidrs refuses: no setting allows it.
	Denied []Range `json:"denied"`
	// Always is what is refused unless the configuration file allows it for
	// one purpose.
	Always []Rule `json:"always"`
}

// Now is the lists in force.
func Now() Lists {
	out := Lists{Denied: ranges(egressguard.DeniedRanges()), Always: []Rule{}}
	for _, r := range egressguard.Rules() {
		names := r.Names
		if names == nil {
			names = []string{}
		}
		out.Always = append(out.Always, Rule{Reason: r.Class, Ranges: ranges(r.Ranges), Names: names})
	}
	return out
}

// countedBits is how large a range is counted: up to 2 to the power of it.
const countedBits = 32

func ranges(texts []string) []Range {
	out := make([]Range, 0, len(texts))
	for _, text := range texts {
		r := Range{Range: text}
		if p, err := netip.ParsePrefix(text); err == nil {
			if free := p.Addr().BitLen() - p.Bits(); free <= countedBits {
				r.Addresses = int64(math.Exp2(float64(free)))
			}
		}
		out = append(out, r)
	}
	return out
}
