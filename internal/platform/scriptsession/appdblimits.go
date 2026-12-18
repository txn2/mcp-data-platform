package scriptsession

import (
	"context"

	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ConnectionLimits are the bounds one application database puts on each
// statement a script sends it (#3165).
type ConnectionLimits struct {
	Connection string `json:"connection"`
	toolkit.StatementLimits
}

// AppDBLimits lists the limits of each application database the identity on
// ctx may use, by name; one it may not use is left out, its name included.
func AppDBLimits(ctx context.Context) []ConnectionLimits {
	out := []ConnectionLimits{}
	a := installed.Load()
	if a == nil || a.Runner == nil {
		return out
	}
	lister, ok := a.Runner().(toolkit.ConnectionLister)
	if !ok {
		return out
	}
	for _, conn := range lister.ListConnections() {
		if conn.Statement == nil {
			continue
		}
		if a.Authorize != nil {
			if _, err := a.Authorize(ctx, conn.Name); err != nil {
				continue
			}
		}
		out = append(out, ConnectionLimits{Connection: conn.Name, StatementLimits: *conn.Statement})
	}
	return out
}
