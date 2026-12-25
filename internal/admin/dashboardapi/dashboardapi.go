// Package dashboardapi serves the Dashboard: what needs attention, the calls of
// tools (#3435), the requests to connected APIs (#3436), and the running copies
// of the platform with what it depends on (#3437).
//
// Who may ask: every route is behind the administrators' sign-in. The answers
// hold numbers and the names of people, keys, tools, connections and copies,
// never an argument, an answer or an address of a connected system.
package dashboardapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/deliveryapi"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/apinumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/copies"
	"github.com/txn2/mcp-data-platform/internal/platform/platformstate"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
)

// Config is what the routes read.
type Config struct {
	// DB is nil without a database.
	DB *sql.DB
	// Calls reads the audit log, nil where calls are not recorded.
	Calls *callnumbers.Log
	// Tools is how many tools there are.
	Tools func(ctx context.Context) int
	APIs  *apinumbers.Reader
	// Copies reads about the running copies.
	Copies *copies.Reader
	// Depends is what the platform depends on.
	Depends func(ctx context.Context) []platformstate.Dependency
	// Traffic is the counts of the requests to sites, nil without sites, and
	// Counting whether they are recorded.
	Traffic  *sitetraffic.Store
	Counting func() bool
	// Deliveries is nil without a database.
	Deliveries *deliveryapi.Config

	last checked
}

// Register adds the routes to mux behind auth, the administrators' sign-in.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, c *Config) {
	mux.Handle("GET /api/v1/admin/dashboard/attention", auth(http.HandlerFunc(c.attention)))
	mux.Handle("GET /api/v1/admin/dashboard/mcp", auth(http.HandlerFunc(c.mcp)))
	mux.Handle("GET /api/v1/admin/dashboard/api", auth(http.HandlerFunc(c.api)))
	mux.Handle("GET /api/v1/admin/dashboard/rhythm", auth(http.HandlerFunc(c.rhythm)))
	mux.Handle("GET /api/v1/admin/dashboard/health", auth(http.HandlerFunc(c.health)))
	mux.Handle("GET /api/v1/admin/dashboard/health/copies/{name}", auth(http.HandlerFunc(c.copyHistory)))
}

// times are the times a page offers beside days.
var times = []string{"1h", "6h", "24h", "7d", "30d", "90d"}

const usual = "7d"

// Whether something is there to ask.
const (
	on  = "on"
	off = "off"
)

// silent answers a metrics server that is set up and gave no answer.
func silent(w http.ResponseWriter, r *http.Request, what string, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	logged(r, what, err)
	httpjson.WriteError(w, http.StatusServiceUnavailable, "The metrics server did not answer. Try again.")
}

// Activity is the calls of a time.
type Activity struct {
	callnumbers.Numbers
	// Recording is false where the platform keeps no record of calls.
	Recording bool `json:"recording"`
	// Tools is how many tools the platform has.
	Tools int `json:"tools" example:"61"`
	// Other are the recorded events that are no calls.
	Other []callnumbers.Part `json:"other"`
}

// mcp handles GET /api/v1/admin/dashboard/mcp.
//
// @Summary      Read the numbers of the tool calls
// @Description  The calls of a time, the same length of time before, each step of it, and the calls by reason of failure, tool, person, persona, source, kind of tool and connection. Calls that waited for a person are neither worked nor failed.
// @Tags         Audit
// @Produce      json
// @Param        at  query  string  false  "1h, 6h, 24h, 7d (default), 30d, 90d or days such as 2026-12-01..2026-12-05"
// @Param        tz  query  string  false  "Time zone of the days, such as Europe/Berlin"
// @Success      200  {object}  Activity
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/dashboard/mcp [get]
func (c *Config) mcp(w http.ResponseWriter, r *http.Request) {
	const what = "the numbers of the calls"
	p, err := period.Read(r, usual, time.Now(), times...)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	out := Activity{Period: p, Steps: []callnumbers.Step{}, By: map[string]callnumbers.Parts{}, Other: []callnumbers.Part{}, Tools: c.Tools(r.Context())}
	if c.Calls == nil {
		httpjson.WriteJSON(w, http.StatusOK, out)
		return
	}
	out.Recording = true
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) {
		out.Numbers, err = c.Calls.Numbers(ctx, p, callnumbers.Of{Kinds: callnumbers.ToolCalls})
		return err
	})
	g.Go(func() (err error) { out.Other, err = c.Calls.OtherEvents(ctx, p); return err })
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// Requests are the requests to connected APIs in a time.
type Requests struct {
	// Metrics is off where the platform has no metrics server. Then there are
	// no numbers.
	Metrics string `json:"metrics" example:"on" enums:"on,off"`
	*apinumbers.Numbers
}

// api handles GET /api/v1/admin/dashboard/api.
//
// @Summary      Read the numbers of the requests to connected APIs
// @Description  The requests the platform sent in a time, the same length of time before and each step of it: for all connections, for one, or for one endpoint of it. A step with measured false is one the metrics server knows nothing about. The numbers of the parts add up to the whole.
// @Tags         Audit
// @Produce      json
// @Param        at          query  string  false  "1h, 6h, 24h, 7d (default), 30d, 90d or days such as 2026-12-01..2026-12-05"
// @Param        tz          query  string  false  "Time zone of the days"
// @Param        connection  query  string  false  "One connection"
// @Param        endpoint    query  string  false  "One endpoint of it, by the key the connection's numbers give"
// @Success      200  {object}  Requests
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/dashboard/api [get]
func (c *Config) api(w http.ResponseWriter, r *http.Request) {
	const what = "the numbers of the requests"
	p, err := period.Read(r, usual, time.Now(), times...)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	of := apinumbers.Of{Connection: r.URL.Query().Get("connection"), Endpoint: r.URL.Query().Get("endpoint")}
	if of.Endpoint != "" && of.Connection == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "Name the connection of the endpoint.")
		return
	}
	out, err := c.APIs.Numbers(r.Context(), p, of)
	switch {
	case errors.Is(err, promread.ErrNone):
		httpjson.WriteJSON(w, http.StatusOK, Requests{Metrics: off})
	case err != nil:
		silent(w, r, what, err)
	case unknown(out):
		httpjson.WriteError(w, http.StatusNotFound, "There is no connection with this name.")
	default:
		httpjson.WriteJSON(w, http.StatusOK, Requests{Metrics: on, Numbers: out})
	}
}

// unknown reports a connection that is not set up, was never deleted and had
// no requests.
func unknown(n *apinumbers.Numbers) bool {
	c := n.Connection
	return c != nil && c.Gone && c.GoneAt == nil && c.Requests == 0 && (n.Before == nil || n.Before.Requests == 0)
}

// Rhythm is how much came in every hour of the last seven days.
type Rhythm struct {
	// Metrics is off for requests that came in where the platform has no metrics
	// server, and for calls where they are not recorded.
	Metrics string `json:"metrics" example:"on" enums:"on,off"`
	// Hours are 168 hours, the running one last.
	Hours []Hour `json:"hours"`
}

// Hour is one hour.
type Hour struct {
	At    time.Time `json:"at"`
	Count int64     `json:"count" example:"14"`
}

const whatHours = "the hours of the last days"

// rhythm handles GET /api/v1/admin/dashboard/rhythm.
//
// @Summary      Read when the platform is used
// @Description  The calls of tools, or the requests of programs that came in, for each of the last 168 hours.
// @Tags         Audit
// @Produce      json
// @Param        of  query  string  false  "calls (default) or came_in"
// @Param        tz  query  string  false  "Time zone the hours are given in"
// @Success      200  {object}  Rhythm
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/dashboard/rhythm [get]
func (c *Config) rhythm(w http.ResponseWriter, r *http.Request) {
	now, err := period.Read(r, "1h", time.Now(), "1h")
	if err != nil {
		listanswer.Failed(w, r, whatHours, err)
		return
	}
	week := period.Week(now.Place, time.Now())
	counts, ok := c.perHour(w, r, week)
	if !ok {
		return
	}
	out := Rhythm{Metrics: off, Hours: []Hour{}}
	if counts != nil {
		out.Metrics = on
		for i, at := range week.Starts {
			out.Hours = append(out.Hours, Hour{At: at, Count: counts[i]})
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// perHour counts what the request asks for in each hour of week, nil where it
// is not recorded. It answers a request that fails, and is false then.
func (c *Config) perHour(w http.ResponseWriter, r *http.Request, week period.Period) (counts []int64, ok bool) {
	var err error
	switch r.URL.Query().Get("of") {
	case "came_in":
		counts, err = c.APIs.CameIn(r.Context(), week)
		if err != nil && !errors.Is(err, promread.ErrNone) {
			silent(w, r, whatHours, err)
			return nil, false
		}
	case "", "calls":
		if c.Calls == nil {
			return nil, true
		}
		if counts, err = c.Calls.PerStep(r.Context(), week); err != nil {
			listanswer.Failed(w, r, whatHours, err)
			return nil, false
		}
	default:
		httpjson.WriteError(w, http.StatusBadRequest, "of is calls or came_in.")
		return nil, false
	}
	return counts, true
}
