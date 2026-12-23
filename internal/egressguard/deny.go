package egressguard

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
)

// ClassDenied is an address in a range the deployment's egress.deny_cidrs
// lists (#3181).
const ClassDenied = "denied"

const (
	// deniedReason is what a refusal says of an address the deployment's own
	// list refuses: never which range, which would tell a caller how the
	// operator's network is laid out.
	deniedReason = "address range refused by this deployment"

	// ipv4Bits and mappedBits place an IPv4 prefix inside the IPv4-mapped
	// IPv6 form, ::ffff:0:0/96.
	ipv4Bits   = 32
	mappedBits = 96
)

// Config is the platform configuration's egress section.
type Config struct {
	// DenyCIDRs are ranges no guarded fetch reaches, beside the ones the
	// guard always refuses. They win over every allow list.
	DenyCIDRs []string `yaml:"deny_cidrs"`
	// OAuthRegistrationAllowPrivateCIDRs are the private ranges an MCP
	// connection's automatic client registration may reach (#3249): its server,
	// the sign-in service that server names, and that service's addresses. The
	// deny list wins over it.
	OAuthRegistrationAllowPrivateCIDRs []string `yaml:"oauth_registration_allow_private_cidrs"`
}

// Validate refuses an entry that is not an address range, naming it.
func (c Config) Validate() error {
	if _, err := parseDenied(c.DenyCIDRs); err != nil {
		return err
	}
	return parseRegistrationAllowed(c.OAuthRegistrationAllowPrivateCIDRs)
}

// denied is the deployment's deny list, read by every guard at each dial.
// One process-wide value rather than an argument of New, so a feature that
// builds a guard cannot leave it out.
//
// One process-wide operator setting, like outbound's default recorder.
var denied atomic.Pointer[[]netip.Prefix]

// Configure puts c's deny list in force for every guard, those already built
// included, and its registration list for each guard ForRegistration builds.
// An entry that does not parse leaves both as they were.
func Configure(c Config) error {
	prefixes, err := parseDenied(c.DenyCIDRs)
	if err != nil {
		return err
	}
	if err := parseRegistrationAllowed(c.OAuthRegistrationAllowPrivateCIDRs); err != nil {
		return err
	}
	allowed := slices.Clone(c.OAuthRegistrationAllowPrivateCIDRs)
	registrationAllowed.Store(&allowed)
	denied.Store(&prefixes)
	return nil
}

func parseDenied(cidrs []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		p, err := parseDeniedRange(c)
		if err != nil {
			return nil, fmt.Errorf("egress.deny_cidrs: %q is not an address range such as 203.0.113.0/24: %w", c, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// parseDeniedRange reads one entry. A range written in the IPv4-mapped form is
// kept as the IPv4 range it names: addresses are compared unmapped, so it
// would match nothing as written.
func parseDeniedRange(c string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(c))
	if err != nil {
		return netip.Prefix{}, err //nolint:wrapcheck // parseDenied names the entry
	}
	if !p.Addr().Is4In6() {
		return p.Masked(), nil
	}
	if p.Bits() < mappedBits {
		return netip.Prefix{}, fmt.Errorf("an IPv4-mapped range starts at /%d; write it as an IPv4 range", mappedBits)
	}
	return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-mappedBits).Masked(), nil
}

// DeniedRanges is the deny list in force, as the guard compares it: each range
// masked, an IPv4-mapped one as IPv4. Empty when there is none.
func DeniedRanges() []string {
	out := []string{}
	if list := denied.Load(); list != nil {
		for _, p := range *list {
			out = append(out, p.String())
		}
	}
	return out
}

// denying reports whether any range is listed.
func denying() bool {
	list := denied.Load()
	return list != nil && len(*list) > 0
}

// Denied reports whether the deployment's deny list refuses a. An IPv6
// address that carries an IPv4 one (mapped, NAT64, 6to4) is refused with the
// IPv4 address it reaches.
//
// It is apart from Classify on purpose: Classify says which addresses are
// internal, and an address an operator refuses is not one for being refused.
func Denied(a netip.Addr) bool {
	if !denying() {
		return false
	}
	list := *denied.Load()
	// Prefix.Contains is false for every address with a zone.
	a = a.Unmap().WithZone("")
	if containsAny(list, a) {
		return true
	}
	for _, v4 := range embeddedIPv4(a) {
		if containsAny(list, v4) {
			return true
		}
	}
	return false
}

// embeddedIPv4 is every IPv4 address a, in one of embeddedIPv4Prefixes, may
// reach: bytes 2 to 5 of a 6to4 address; the last four of any other, and for
// the local-use NAT64 range also where RFC 6052 puts them after a /48.
func embeddedIPv4(a netip.Addr) []netip.Addr {
	if a.Is4() || !containsAny(embeddedIPv4Prefixes, a) {
		return nil
	}
	b := a.As16()
	if sixToFourPrefix.Contains(a) {
		return []netip.Addr{netip.AddrFrom4([4]byte(b[2:6]))}
	}
	return []netip.Addr{
		netip.AddrFrom4([4]byte(b[12:16])),
		netip.AddrFrom4([4]byte{b[6], b[7], b[9], b[10]}),
	}
}

// RefuseDenied is the refusal of host, which resolved to a, when the deny
// list holds a, and nil when it does not: for a check that resolves and dials
// for itself.
func RefuseDenied(host string, a netip.Addr) error {
	if !Denied(a) {
		return nil
	}
	return &BlockedError{Host: host, Reason: deniedReason, Class: ClassDenied}
}
