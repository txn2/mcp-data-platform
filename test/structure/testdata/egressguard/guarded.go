// Package egressguard holds the shapes TestUnguardedOutbound reads.
package egressguard

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/outbound"
)

func guarded() (*http.Client, error) {
	g, err := egressguard.New(nil)
	if err != nil {
		return nil, err
	}
	return outbound.NewClient(outbound.Options{Base: g.Transport()}), nil
}
