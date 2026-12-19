package egressguard

import (
	"net/netip"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

func classifies(a netip.Addr) bool { return egressguard.Classify(a) == "" }
