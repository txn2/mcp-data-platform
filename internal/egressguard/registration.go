package egressguard

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
)

// RegistrationField names, for a refusal, the setting that lists the private
// ranges an automatic client registration may reach (#3249).
const RegistrationField = "egress.oauth_registration_allow_private_cidrs"

// registrationAllowed is that list, put in force beside the deny list: every
// address of an automatic registration is read from a server's own metadata, so
// the discovery, the registration and each later token request dial through the
// one guard ForRegistration builds.
//
// One process-wide operator setting, like the deny list.
var registrationAllowed atomic.Pointer[[]string]

// parseRegistrationAllowed refuses an entry that is not an address range,
// naming the setting and the entry.
func parseRegistrationAllowed(cidrs []string) error {
	for _, c := range cidrs {
		if _, err := netip.ParsePrefix(strings.TrimSpace(c)); err != nil {
			return fmt.Errorf(RegistrationField+": %q is not an address range such as 10.20.0.0/16: %w", c, err)
		}
	}
	return nil
}

// ForRegistration is the guard an automatic client registration, and every
// token request to the addresses it found, dials through.
func ForRegistration() (*Guard, error) {
	var allow []string
	if list := registrationAllowed.Load(); list != nil {
		allow = slices.Clone(*list)
	}
	return New(allow)
}

// Check resolves host and refuses it as a dial would, without connecting: for
// an address the platform hands to a browser instead of dialing it. A host with
// one permitted address is permitted, as a dial would reach it.
func (g *Guard) Check(ctx context.Context, host string) error {
	internalName := hostnameBlocked(host)
	if internalName && len(g.allowPrivate) == 0 {
		return &BlockedError{Host: host, Reason: reasonInternalName, Class: ClassInternalHostname}
	}
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return fmt.Errorf("egressguard: resolving %q: %w", host, err)
	}
	refused := fmt.Errorf("egressguard: host %q resolved to no addresses", host)
	for _, a := range addrs {
		if refused = g.vet(host, a, internalName); refused == nil {
			return nil
		}
	}
	return refused
}
