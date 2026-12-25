//go:build integration

package changesapi

import (
	"github.com/txn2/mcp-data-platform/internal/toollist"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	list := logQuery(toollist.Titles{"search": "Two words"})
	return map[string]string{"list": list.Sample("c.id"), "readSQL": readSQL}
}
