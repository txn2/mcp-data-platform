package egressguard

import (
	nhttp "net/http"
	"net/netip"
)

func handmade(a netip.Addr) *nhttp.Transport {
	if a.IsPrivate() {
		return nil
	}
	return &nhttp.Transport{}
}
