package scriptwiring

import (
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epwire"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// ScriptRenamer is the script renamer manage_script update rename_to and the
// portal's rename route share (#2875): the store over db, the approvals an
// agent's rename of a released application's part waits on, the audit each
// rename is recorded in, and the persona a request names. Nil without a
// database.
func ScriptRenamer(db *sql.DB, endpoints *epwire.Endpoints, logger middleware.AuditLogger, authority func([]string) (string, bool)) *scriptrename.Renamer {
	if db == nil {
		return nil
	}
	r := &scriptrename.Renamer{Store: scriptrename.NewStore(db)}
	if endpoints != nil && endpoints.Approvals != nil {
		r.Approvals = endpoints.Approvals
	}
	if logger != nil {
		r.Audit = logger
	}
	if authority != nil {
		r.PersonaOf = func(roles []string) string { name, _ := authority(roles); return name }
	}
	return r
}
