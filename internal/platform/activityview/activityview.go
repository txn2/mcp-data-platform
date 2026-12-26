// Package activityview answers the Overview of a person's own activity
// (#3310): how many calls they and their assistants made in a time, how many
// failed, how long they took, and the same for the time of the same length
// before it.
//
// The one route is the caller's own: their id is in every statement, and there
// is no parameter that names a person.
package activityview

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

const (
	topTools = 8
	slowest  = 5
)

// Totals are the numbers of one time. The times are null when nothing ran.
type Totals struct {
	Calls  int `json:"calls" example:"312"`
	Failed int `json:"failed" example:"9"`
	// Median is what half of the calls took less than, in milliseconds, and
	// P95 what 19 of 20 did.
	Median *float64 `json:"median_ms" example:"640"`
	P95    *float64 `json:"p95_ms" example:"3900"`
}

// Part is one bar of the charts: from its start until the next one's. The
// last one of a time that is not over ends now.
type Part struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Totals
}

// Tool is how often one tool was used.
type Tool struct {
	Tool string `json:"tool" example:"trino_query"`
	// Title is what a person reads for the tool: its name, when the platform no
	// longer has it.
	Title  string `json:"title" example:"Run a query"`
	Calls  int    `json:"calls" example:"84"`
	Failed int    `json:"failed" example:"3"`
}

// Slow is one of the calls that took longest.
type Slow struct {
	EventID   string `json:"event_id" example:"evt_a1b2c3d4e5f6"`
	SessionID string `json:"session_id,omitempty" example:"dps_9f2c1a4b8e7d6c5a"`
	// CallID opens the page of the call, for a query or a request.
	CallID     string    `json:"call_id,omitempty" example:"9b1c0f26-1a3e-4c5f-9d0b-2f7a6e5c4d31"`
	Tool       string    `json:"tool" example:"trino_query"`
	Title      string    `json:"title" example:"Run a query"`
	Purpose    string    `json:"purpose,omitempty" example:"Weekly sales for the north stores"`
	At         time.Time `json:"at"`
	DurationMS int64     `json:"duration_ms" example:"19840"`
}

// Overview is a person's activity in one time.
type Overview struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Step is what one part of the charts covers.
	Step  string `json:"step" example:"day" enums:"5m,hour,day"`
	Total Totals `json:"total"`
	// Before is the time just before, up to the same point of its last hour or
	// day. It is null when that is longer ago than calls are kept.
	Before *Totals `json:"before"`
	Parts  []Part  `json:"parts"`
	// Tools are the most used ones, and ToolCount how many there are.
	Tools         []Tool `json:"tools"`
	ToolCount     int    `json:"tool_count" example:"9"`
	Slowest       []Slow `json:"slowest"`
	RetentionDays int    `json:"retention_days" example:"90"`
	// Ever is whether anything ran at all while calls are kept.
	Ever bool `json:"ever"`
}

// Deps is what the route needs.
type Deps struct {
	DB *sql.DB
	// Wrap is the portal's authentication, and Caller the id of who asks, ""
	// for nobody.
	Wrap          func(http.Handler) http.Handler
	Caller        func(*http.Request) string
	RetentionDays int
	// Title is what a person reads for a tool.
	Title func(ctx context.Context, tool string) string
}

// Mount serves the route.
func Mount(mux *http.ServeMux, d Deps) {
	mux.Handle("GET /api/v1/portal/activity/summary", d.Wrap(http.HandlerFunc(d.serve)))
}

// serve answers the overview.
//
// @Summary      My activity
// @Description  How many calls the caller and their assistants made in a time, how many failed and how long they took, with the time before it, the parts for the charts, the most used tools and the slowest calls, each tool with its title. f.at is one of 1h, 24h, 7d (the default), 30d, 90d, or days such as 2026-12-01..2026-12-05, whole ones of the time zone tz. A time that goes on until now ends inside its last part: 1h is twelve times five minutes and 24h is 24 hours of the clock, and 7d today and the six days before it. It is compared with the same number of parts before, up to the same point of the last one. total and parts count the same calls.
// @Tags         Portal
// @Produce      json
// @Param        f.at  query  string  false  "Time (default 7d)"
// @Param        tz    query  string  false  "Time zone of the days, such as Europe/Berlin"
// @Success      200  {object}  Overview
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/activity/summary [get]
func (d Deps) serve(w http.ResponseWriter, r *http.Request) {
	user := d.Caller(r)
	if user == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	req, err := listquery.Read(r, listquery.Fields{Filters: []string{"at"}, Times: []string{"at"}})
	var span period.Period
	now := time.Now()
	if err == nil {
		span, err = timeOf(req, now, d.RetentionDays)
	}
	var out *Overview
	if err == nil {
		out, err = d.read(r.Context(), user, span, span.Kept(d.RetentionDays, now))
	}
	var refused *listquery.RefusedError
	switch {
	case errors.As(err, &refused):
		httpjson.WriteError(w, http.StatusBadRequest, refused.Error())
	case err != nil:
		reqlog.Failed(r, "reading a person's activity failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "your activity could not be read")
	default:
		httpjson.WriteJSON(w, http.StatusOK, out)
	}
}

// times are the times the page offers beside days.
var times = []string{listquery.LastHour, listquery.LastDay, listquery.LastWeek, listquery.LastMonth, "90d"}

// timeOf is the time a request asks for, in whole steps of the caller's time
// zone, and the time before it. Days that are not kept any more are left out.
func timeOf(req listquery.Request, now time.Time, retentionDays int) (period.Period, error) {
	value := listquery.LastWeek
	if chosen := req.Filters["at"]; len(chosen) == 1 {
		value = chosen[0]
	} else if len(chosen) > 1 {
		return period.Period{}, &listquery.RefusedError{Msg: "choose one time"}
	}
	if !strings.Contains(value, "..") && !slices.Contains(times, value) {
		return period.Period{}, &listquery.RefusedError{Msg: "f.at is one of " + strings.Join(times, ", ") + ", or days such as 2026-12-01..2026-12-05"}
	}
	p, err := period.Of(value, req.Zone, now)
	if err != nil {
		return p, fmt.Errorf("reading the time: %w", err)
	}
	y, m, d := now.In(p.Place).Date()
	kept := time.Date(y, m, d-retentionDays, 0, 0, 0, 0, p.Place)
	if !p.To.After(kept) {
		return p, &listquery.RefusedError{Msg: fmt.Sprintf("choose a time in the last %d days: older calls are not kept", retentionDays)}
	}
	if p.From.Before(kept) {
		last := p.To.Add(-time.Nanosecond)
		p, err = period.Of(kept.Format(time.DateOnly)+".."+last.Format(time.DateOnly), p.Place, now)
	}
	if err != nil {
		return p, fmt.Errorf("reading the time: %w", err)
	}
	return p, nil
}

const (
	totals = `COUNT(*), COUNT(*) FILTER (WHERE ` + audit.SQLFailed + `),
		percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms), percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms)`
	mine = ` FROM audit_logs WHERE user_id = $1 AND timestamp >= $2 AND timestamp < $3`
)

func (d Deps) read(ctx context.Context, user string, w period.Period, compared bool) (*Overview, error) {
	out := &Overview{From: w.From, To: w.To, Step: w.Step, RetentionDays: d.RetentionDays, Tools: []Tool{}, Slowest: []Slow{}}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.Total, err = d.totals(ctx, user, w.From, w.To); return err })
	if compared {
		g.Go(func() error {
			before, err := d.totals(ctx, user, w.BeforeFrom, w.BeforeTo)
			out.Before = &before
			return err
		})
	}
	g.Go(func() (err error) { out.Parts, err = d.parts(ctx, user, w); return err })
	g.Go(func() (err error) { out.Tools, out.ToolCount, err = d.tools(ctx, user, w); return err })
	g.Go(func() (err error) { out.Slowest, err = d.slowest(ctx, user, w); return err })
	g.Go(func() error {
		return d.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM audit_logs WHERE user_id = $1)`, user).Scan(&out.Ever)
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading activity: %w", err)
	}
	return out, nil
}

func (d Deps) totals(ctx context.Context, user string, from, to time.Time) (t Totals, err error) {
	err = d.DB.QueryRowContext(ctx, `SELECT `+totals+mine, user, from, to).Scan(&t.Calls, &t.Failed, &t.Median, &t.P95)
	if err != nil {
		return t, fmt.Errorf("counting calls: %w", err)
	}
	return t, nil
}

// parts counts each part of the window. width_bucket finds the part a call is
// in among the starts, so a day is the caller's own, 23 or 25 hours included.
func (d Deps) parts(ctx context.Context, user string, w period.Period) ([]Part, error) {
	out := make([]Part, len(w.Starts))
	at := make([]string, len(w.Starts))
	for i, from := range w.Starts {
		out[i].From, out[i].To = from, w.To
		if i > 0 {
			out[i-1].To = from
		}
		at[i] = from.Format(time.RFC3339Nano)
	}
	err := d.each(ctx, `SELECT width_bucket(timestamp, $4::timestamptz[]), `+totals+mine+` GROUP BY 1`, func(rows *sql.Rows) error {
		var n int
		var t Totals
		if err := rows.Scan(&n, &t.Calls, &t.Failed, &t.Median, &t.P95); err != nil {
			return fmt.Errorf("reading a part: %w", err)
		}
		if n > 0 && n <= len(out) {
			out[n-1].Totals = t
		}
		return nil
	}, user, w.From, w.To, pq.Array(at))
	return out, err
}

func (d Deps) tools(ctx context.Context, user string, w period.Period) (out []Tool, all int, err error) {
	out = []Tool{}
	err = d.each(ctx, `SELECT tool_name, COUNT(*), COUNT(*) FILTER (WHERE `+audit.SQLFailed+`), COUNT(*) OVER ()`+mine+`
		GROUP BY tool_name ORDER BY 2 DESC, 1 LIMIT $4`, func(rows *sql.Rows) error {
		var t Tool
		if err := rows.Scan(&t.Tool, &t.Calls, &t.Failed, &all); err != nil {
			return fmt.Errorf("reading a tool: %w", err)
		}
		t.Title = d.Title(ctx, t.Tool)
		out = append(out, t)
		return nil
	}, user, w.From, w.To, topTools)
	return out, all, err
}

func (d Deps) slowest(ctx context.Context, user string, w period.Period) ([]Slow, error) {
	out := []Slow{}
	err := d.each(ctx, `SELECT s.id, COALESCE(s.session_id, ''), COALESCE(c.id::text, ''), s.tool_name, COALESCE(s.purpose, ''), s.timestamp, s.duration_ms
		FROM (SELECT id, session_id, tool_name, purpose, timestamp, duration_ms`+mine+` AND duration_ms > 0 ORDER BY duration_ms DESC, id LIMIT $4) s
		LEFT JOIN call_records c ON c.event_id = s.id ORDER BY s.duration_ms DESC, s.id`, func(rows *sql.Rows) error {
		var s Slow
		if err := rows.Scan(&s.EventID, &s.SessionID, &s.CallID, &s.Tool, &s.Purpose, &s.At, &s.DurationMS); err != nil {
			return fmt.Errorf("reading a slow call: %w", err)
		}
		s.Title = d.Title(ctx, s.Tool)
		out = append(out, s)
		return nil
	}, user, w.From, w.To, slowest)
	return out, err
}

func (d Deps) each(ctx context.Context, query string, row func(*sql.Rows) error, args ...any) error {
	rows, err := d.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("reading calls: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := row(rows); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading calls: %w", err)
	}
	return nil
}
