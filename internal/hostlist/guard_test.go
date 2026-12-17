package hostlist

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

// The dial of a connection with additional hosts: a listed host passes the
// guard when the base host is public, and dials as before when the base host
// is internal; the base host and unlisted hosts dial as before.
func TestGuardDial(t *testing.T) {
	errNext, errGuarded := errors.New("next"), errors.New("guarded")
	g := guard{
		base:       "api.example.com",
		additional: map[string]bool{"payouts.example.com": true, "::1": true},
		next:       func(context.Context, string, string) (net.Conn, error) { return nil, errNext },
		guarded:    func(context.Context, string, string) (net.Conn, error) { return nil, errGuarded },
		internal:   func(context.Context, string) bool { return false },
	}
	ctx := context.Background()
	for addr, want := range map[string]error{
		"payouts.example.com:443": errGuarded,
		"PAYOUTS.example.com:443": errGuarded,
		"[::1]:8443":              errGuarded,
		"api.example.com:443":     errNext,
		"other.example.com:443":   errNext,
		"no-port":                 errNext,
	} {
		if _, err := g.dial(ctx, "tcp", addr); !errors.Is(err, want) {
			t.Errorf("dial %s = %v; want %v", addr, err, want)
		}
	}
	g.internal = func(context.Context, string) bool { return true }
	if _, err := g.dial(ctx, "tcp", "payouts.example.com:443"); !errors.Is(err, errNext) {
		t.Errorf("an internal base host: dial = %v; want the plain dial", err)
	}
}

func TestGuard(t *testing.T) {
	next := DialFunc(func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("next") })
	if _, err := (List{}).Guard(next)(context.Background(), "tcp", "a:1"); err == nil || err.Error() != "next" {
		t.Fatalf("with no hosts the dial is next's: %v", err)
	}
	// A listed host beside a public base is guarded: one that resolves to
	// loopback is refused by the guard, never dialed.
	d := List{BaseURL: "https://api.example.com", Hosts: []string{"localhost"}}.Guard(next)
	_, err := d(context.Background(), "tcp", "localhost:443")
	if _, ok := errors.AsType[*egressguard.BlockedError](err); !ok {
		t.Errorf("err = %v; want the guard's refusal", err)
	}
}
