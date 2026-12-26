// Package conncallsapi answers what the calls of the last days say to an
// administrator who sets up a connection: how many a handler would work on
// before it is saved (#3463), a call to start a test from (#3464), and the
// paths of an API that were called (#3462).
//
// Who may see what: every route stands behind the administrators' sign-in. The
// answers hold who called what and, for a list to choose from, a short piece
// of the path or the statement as the audit log keeps it, never a whole body.
package conncallsapi

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/internal/conncalls"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	base = "/api/v1/admin/connections/{kind}/{name}/calls"
	what = "the calls"

	fitDays  = 7
	pathDays = 30
	maxDays  = 90
	maxBody  = 256 << 10
	// patience is how long one question reads the log.
	patience = 20 * time.Second
)

// Shapes reads a call as the handlers read it (callrun.Evaluator).
type Shapes interface {
	BuildCall(ctx context.Context, pc *middleware.PlatformContext, tool string, args map[string]any) *callhandler.Call
}

// Config is what the routes read.
type Config struct {
	DB *sql.DB
	// CallName is the name the calls of a connection carry.
	CallName func(name string) string
	// Shapes is nil on a deployment that runs no handlers.
	Shapes Shapes
	// Template is the path of the operation in the description of an API that
	// a method and a path are, "" when the description has none. Described is
	// whether the connection has a description.
	Template  func(ctx context.Context, connection, method, path string) string
	Described func(ctx context.Context, connection string) bool
	Marks     interface {
		List(ctx context.Context, connection string) ([]apireadop.Operation, error)
	}
}

type api struct{ Config }

// Register adds the routes behind the administrators' sign-in.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, cfg Config) {
	a := &api{cfg}
	mux.Handle("GET "+base+"/recent", auth(http.HandlerFunc(a.recent)))
	mux.Handle("GET "+base+"/paths", auth(http.HandlerFunc(a.paths)))
	mux.Handle("POST "+base+"/fit", auth(http.HandlerFunc(a.fit)))
}

// connection is the name the calls of the connection in the path carry.
func (a *api) connection(r *http.Request) string {
	name := r.PathValue("name")
	if a.CallName != nil {
		return a.CallName(name)
	}
	return name
}

// daysOf reads how many days back a question goes.
func daysOf(r *http.Request, usual int) (int, error) {
	text := r.URL.Query().Get("days")
	if text == "" {
		return usual, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 || n > maxDays {
		return 0, &listquery.RefusedError{Msg: "days is a number from 1 to " + strconv.Itoa(maxDays)}
	}
	return n, nil
}

// Looked says how much of the log an answer is made from.
type Looked struct {
	Days int `json:"days" example:"7"`
	// Calls is how many calls were read, and All whether that is each of them:
	// of more than 20,000 only the newest are read, back to Since.
	Calls int       `json:"calls_read" example:"1204"`
	All   bool      `json:"all_read"`
	Since time.Time `json:"since"`
}

// each reads the calls of days on the connection of r.
func (a *api) each(r *http.Request, days int, fn func(ctx context.Context, c conncalls.Call)) (Looked, error) {
	ctx, done := context.WithTimeout(r.Context(), patience)
	defer done()
	read, err := conncalls.Each(ctx, a.DB, a.connection(r), time.Now().AddDate(0, 0, -days), func(c conncalls.Call) { fn(ctx, c) })
	if err != nil && ctx.Err() != nil && r.Context().Err() == nil {
		err = &listquery.RefusedError{Code: listquery.TooMuch, Msg: "Loading this many calls takes too long. Choose a shorter period."}
	}
	return Looked{Days: days, Calls: read.Calls, All: read.All, Since: read.Oldest}, err
}

// shape is c as a handler is matched against it.
func (a *api) shape(ctx context.Context, connection string, c conncalls.Call) *callhandler.Call {
	pc := &middleware.PlatformContext{Connection: connection, UserEmail: c.User, PersonaName: c.Persona, ToolkitKind: c.Kind}
	out := a.Shapes.BuildCall(ctx, pc, c.Tool, c.Args)
	out.Time = c.At
	return out
}
