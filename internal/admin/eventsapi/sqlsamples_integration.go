//go:build integration

package eventsapi

import (
	"github.com/txn2/mcp-data-platform/internal/toollist"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	list := (&Config{}).list(toollist.Titles{"search": "Two words"})
	// A handler is named by its id.
	handler := list.Filters["handler"]
	handler.Fixed = []string{"6f1c1e52-6a3c-4d7e-9a51-1f6d5c1f0a11"}
	list.Filters["handler"] = handler
	return map[string]string{"list": list.Sample(columns...)}
}
