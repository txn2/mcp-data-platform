package egressguard

import (
	"net"
	"net/netip"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

func asks(a netip.Addr) *net.Dialer {
	if egressguard.Classify(a) != "" || egressguard.Denied(a) {
		return nil
	}
	return &net.Dialer{}
}
