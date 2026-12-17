package hostlist

import (
	"context"
	"net"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

// DialFunc is http.Transport's DialContext.
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// guard decides how a connection with additional hosts dials: the base host
// and any host not on the list as before, a listed host through the egress
// guard unless the base host is internal, so listing a host never reaches an
// internal address a public base would not.
type guard struct {
	base       string
	additional map[string]bool
	next       DialFunc
	guarded    DialFunc
	internal   func(ctx context.Context, host string) bool
}

// Guard wraps next for the list's hosts; with none it returns next unchanged.
func (l List) Guard(next DialFunc) DialFunc {
	if len(l.Hosts) == 0 {
		return next
	}
	eg, err := egressguard.New(nil)
	if err != nil { // unreachable: no allow-list to parse
		return next
	}
	g := guard{
		base:       l.BaseHost(),
		additional: make(map[string]bool, len(l.Hosts)),
		next:       next,
		guarded:    eg.DialContext,
		internal:   egressguard.Internal,
	}
	for _, h := range l.Hosts {
		g.additional[strings.ToLower(strings.Trim(h, "[]"))] = true
	}
	return g.dial
}

func (g guard) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !g.additional[strings.ToLower(host)] || strings.EqualFold(host, g.base) || g.internal(ctx, g.base) {
		return g.next(ctx, network, addr)
	}
	return g.guarded(ctx, network, addr)
}
