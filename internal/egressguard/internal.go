package egressguard

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
)

// InternalName reports whether host, a hostname or a literal address, is an
// internal destination by its spelling alone: a well-known internal name
// (localhost, *.internal, *.svc.cluster.local) or a literal address that is
// not a public destination. It does not resolve the name.
func InternalName(host string) bool {
	h := strings.Trim(host, "[]")
	if a, err := netip.ParseAddr(h); err == nil {
		return Classify(a) != ""
	}
	return hostnameBlocked(h)
}

// Internal reports whether host is an internal destination: internal by its
// spelling, or resolving to any address that is not public. A name that does
// not resolve is not reported internal. An API connection's additional hosts
// (#3130) may be internal only when its base host is, which this decides. A
// host with an address the deployment's deny list refuses is never internal
// here (#3181), so being refused admits nothing.
func Internal(ctx context.Context, host string) bool {
	return internalVia(ctx, host, func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host) //nolint:wrapcheck // transparent resolver seam
	})
}

func internalVia(ctx context.Context, host string, lookup func(context.Context, string) ([]netip.Addr, error)) bool {
	named := InternalName(host)
	if named && !denying() {
		return true
	}
	addrs, err := addressesOf(ctx, host, lookup)
	if err != nil {
		return named
	}
	if slices.ContainsFunc(addrs, Denied) {
		return false
	}
	return named || slices.ContainsFunc(addrs, func(a netip.Addr) bool { return Classify(a) != "" })
}

// addressesOf is host itself when it is a literal address, else what it
// resolves to.
func addressesOf(ctx context.Context, host string, lookup func(context.Context, string) ([]netip.Addr, error)) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return []netip.Addr{a}, nil
	}
	return lookup(ctx, host)
}
