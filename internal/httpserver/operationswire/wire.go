// Package operationswire assembles what an administrator runs the platform
// with (#3435 to #3448, #3498 to #3501): the Dashboard, the tools and the
// Change log.
package operationswire

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/changesapi"
	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// parts is what more than one page needs.
type parts struct {
	p *platform.Platform
	// db is nil without a database.
	db    *sql.DB
	names *toollist.Names
	// calls reads the audit log, nil where calls are not recorded.
	calls *callnumbers.Log
	admin func(*http.Request) string
	// notify sends email and messages, nil without a database.
	notify *notifydelivery.Handle
	// steps keep what a change replaced, nil without a database.
	steps *undo.Steps
}

// Deps is what the routes need besides the platform.
type Deps struct {
	// Auth is the administrators' sign-in, and Admin who signed in.
	Auth  func() func(http.Handler) http.Handler
	Admin func(*http.Request) string
	// Notify and Steps are nil without a database.
	Notify *notifydelivery.Handle
	Steps  *undo.Steps
}

// Mount adds the routes, each behind the administrators' sign-in.
func Mount(mux *http.ServeMux, p *platform.Platform, d Deps) {
	if p == nil || !p.Config().Admin.IsEnabled() {
		return
	}
	of := parts{p: p, db: p.DB(), names: &toollist.Names{Server: p.MCPServer()}, admin: d.Admin, notify: d.Notify, steps: d.Steps}
	if of.db != nil && p.Config().Audit.IsToolCallLoggingEnabled() {
		of.calls = &callnumbers.Log{DB: of.db, KeptDays: p.Config().Audit.RetentionDays, Titles: of.titles}
	}
	changesapi.Register(mux, d.Auth(), &changesapi.Changes{DB: of.db, Titles: of.titles})
	of.tools(mux, d.Auth())
	of.events(mux, d.Auth())
	of.deliveries(mux, d.Auth())
	of.dashboard(mux, d.Auth())
	of.indexing(mux, d.Auth())
	of.texts(mux, d.Auth())
	of.feedback(mux, d.Auth())
}

func (of parts) titles(ctx context.Context) toollist.Titles { return of.names.Titles(ctx) }
