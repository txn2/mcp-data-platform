package egressguard

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

func TestInternalName(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "api.internal": true, "10.0.0.7": true, "::1": true, "[::1]": true, "169.254.169.254": true,
		"api.example.com": false, "8.8.8.8": false,
	} {
		if got := InternalName(host); got != want {
			t.Errorf("InternalName(%q) = %v; want %v", host, got, want)
		}
	}
}

func TestInternalVia(t *testing.T) {
	lookup := func(addrs ...string) func(context.Context, string) ([]netip.Addr, error) {
		return func(context.Context, string) ([]netip.Addr, error) {
			out := make([]netip.Addr, 0, len(addrs))
			for _, a := range addrs {
				out = append(out, netip.MustParseAddr(a))
			}
			return out, nil
		}
	}
	ctx := context.Background()
	if !internalVia(ctx, "api.corp.example.com", lookup("203.0.113.9", "10.1.2.3")) {
		t.Error("a name with one private answer is internal")
	}
	if internalVia(ctx, "api.example.com", lookup("203.0.113.9")) {
		t.Error("a name with public answers is not internal")
	}
	if !internalVia(ctx, "localhost", nil) {
		t.Error("localhost is internal without a lookup")
	}
	failing := func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	if internalVia(ctx, "nowhere.example", failing) {
		t.Error("a name that does not resolve is not reported internal")
	}
	if !Internal(ctx, "127.0.0.1") {
		t.Error("Internal(127.0.0.1)")
	}
}

// TestInternal runs the resolver on literals, which resolve without a lookup
// on the network.
func TestInternal(t *testing.T) {
	ctx := context.Background()
	if Internal(ctx, "8.8.8.8") {
		t.Error("a public literal reported internal")
	}
	if !Internal(ctx, "10.1.2.3") || !Internal(ctx, "localhost") {
		t.Error("a private literal or localhost reported public")
	}
}
