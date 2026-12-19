package egressguard

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/outbound"
)

func client() *http.Client { return outbound.NewClient(outbound.Options{}) }
