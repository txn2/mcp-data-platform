// Package homewire mounts what the portal's Home, Inbox and Activity pages
// read (#3305 to #3314).
package homewire

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/apibrowse"
	"github.com/txn2/mcp-data-platform/internal/httpserver/notifyhttp"
	"github.com/txn2/mcp-data-platform/internal/platform/activityview"
	"github.com/txn2/mcp-data-platform/internal/platform/calllist"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/sessionlist"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/conversations"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Deps is what the routes are mounted with.
type Deps struct {
	// Wrap is the portal's authentication, and AdminWrap the administrators',
	// nil without their API.
	Wrap, AdminWrap func(http.Handler) http.Handler
	Steps           *undo.Steps
	// Notify is the notifications, nil when they are off.
	Notify *notifydelivery.Handle
	// Promoter publishes calls, nil for a deployment that has nowhere to.
	Promoter *callrecord.Promoter
	// Threads and Reach are the feedback threads and who opens what one is
	// about.
	Threads threads.ThreadStore
	Reach   *threadreach.Reach
	// Discussion is the files and reactions of what was said.
	Discussion threads.Discussion
	// Waiting is the Inbox's Waiting for you, whose rows show the
	// conversation they are about.
	Waiting *waiting.Service
	// APIs describes the operation a recorded call used.
	APIs *apibrowse.API
}

// auditLog is what the pages ask of the audit log besides its rows.
type auditLog interface {
	RetentionDays() int
	SessionsFilled(ctx context.Context) (bool, error)
}

// source is what the pages read from.
type source struct {
	db     *sql.DB
	server *mcp.Server
	// audit is the log of calls and calls what is kept of each, nil when they
	// are off.
	audit auditLog
	calls *callrecord.PostgresStore
	// inbox is how long notifications are kept, and callDays the calls.
	inbox    time.Duration
	callDays int
}

// Mount serves the pages. Without a database they have nothing to read.
func Mount(mux *http.ServeMux, p *platform.Platform, d Deps) {
	if p.DB() == nil {
		return
	}
	from := source{
		db: p.DB(), server: p.MCPServer(), calls: p.Audit().Calls(),
		inbox:    notifydelivery.InboxRetention(p.Config().Notifications.InboxRetentionDays),
		callDays: callrecord.RetentionDays(p.Config().Calls.RetentionDays),
	}
	if store := p.Audit().Store(); store != nil { // a nil store in the interface is not nil
		from.audit = store
	}
	mountPages(mux, from, d)
}

func mountPages(mux *http.ServeMux, from source, d Deps) {
	db := from.db
	if d.Notify != nil {
		(&notifyhttp.ListAPI{DB: db, Steps: d.Steps, UserEmail: callerEmail, Retention: from.inbox}).Mount(mux, d.Wrap)
	}
	talk := &conversations.API{DB: db, Threads: d.Threads, Reach: d.Reach, Discussion: d.Discussion}
	talk.Mount(mux, d.Wrap)
	d.Waiting.Describe(talk.Describe)
	titles := &toollist.Names{Server: from.server}
	title := func(ctx context.Context, tool string) string { return titles.Titles(ctx).Of(tool) }
	if store := from.audit; store != nil {
		sessionlist.Mount(mux, sessionlist.Deps{
			DB: db, Wrap: d.Wrap, Caller: callerID, AdminWrap: d.AdminWrap,
			RetentionDays: store.RetentionDays(), Filled: store.SessionsFilled, Titles: titles.Titles,
		})
		activityview.Mount(mux, activityview.Deps{DB: db, Wrap: d.Wrap, Caller: callerID, RetentionDays: store.RetentionDays(), Title: title})
	}
	if from.calls != nil {
		calllist.Mount(mux, calllist.Deps{
			DB: db, Calls: from.calls, Promoter: d.Promoter, Wrap: d.Wrap, Caller: callerID, AdminWrap: d.AdminWrap,
			ToolTitle: title, RetentionDays: from.callDays, Describe: asked(d.APIs),
			Session: func(ctx context.Context, id string) (string, error) {
				return sessionlist.Title(ctx, db, titles.Titles(ctx), id)
			},
		})
	}
}

// asked reads the operation a recorded call used.
func asked(apis *apibrowse.API) func(*http.Request, string, string, bool) (calllist.Asked, bool) {
	return func(r *http.Request, connection, operation string, everyones bool) (calllist.Asked, bool) {
		op, ok := apis.Described(r, connection, operation, everyones)
		return calllist.Asked{OperationID: op.ID, Spec: op.Spec, Method: op.Method, Path: op.Path, Summary: op.Summary}, ok
	}
}

// callerID is the id a person's calls are recorded under, "" for nobody.
func callerID(r *http.Request) string {
	if u := access.GetUser(r.Context()); u != nil {
		return u.UserID
	}
	return ""
}

// callerEmail is the address of the caller, "" for nobody or for one without.
func callerEmail(r *http.Request) string {
	if u := access.GetUser(r.Context()); u != nil {
		return u.Email
	}
	return ""
}
