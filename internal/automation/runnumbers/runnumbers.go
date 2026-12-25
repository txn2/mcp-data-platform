// Package runnumbers counts how the runs of every automation went, for
// administrators (#3401).
package runnumbers

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/eachrow"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// Numbers is how the runs of a time went.
type Numbers struct {
	period.Period
	Now    Totals `json:"now"`
	Before Totals `json:"before"`
	// Running and Queued are how many run or wait to start at this moment.
	Running int    `json:"running" example:"4"`
	Queued  int    `json:"queued" example:"1"`
	Steps   []Step `json:"steps"`
	// The automations that failed, ran, or took longest the most, and planned
	// runs that did not start; at most 20 each, all of the chosen time.
	FailedMost []Part `json:"failed_most"`
	MostRuns   []Part `json:"most_runs"`
	Longest    []Part `json:"longest"`
	Missed     []Part `json:"missed"`
}

// Totals is the runs of one time together.
type Totals struct {
	Runs    int `json:"runs" example:"4210"`
	Failed  int `json:"failed" example:"12"`
	Skipped int `json:"skipped" example:"3"`
	// UsualMS is the time half of the runs took or less, and MostMS the time 19
	// of 20 did. Absent when none took any.
	UsualMS *int64 `json:"usual_ms,omitempty" example:"4100"`
	MostMS  *int64 `json:"most_ms,omitempty" example:"61000"`
}

// Step is one bar of the chart. Other is runs that are not over, were stopped
// or were not approved.
type Step struct {
	Start   time.Time `json:"start"`
	Done    int       `json:"done" example:"170"`
	Skipped int       `json:"skipped" example:"1"`
	Other   int       `json:"other" example:"2"`
	Failed  int       `json:"failed" example:"3"`
}

// Part is one automation's share of the numbers.
type Part struct {
	ID          string `json:"id" example:"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"`
	Name        string `json:"name" example:"weekly-sales-by-store"`
	DisplayName string `json:"display_name" example:"Weekly sales by store"`
	Runs        int    `json:"runs,omitempty" example:"168"`
	Failed      int    `json:"failed,omitempty" example:"4"`
	UsualMS     int64  `json:"usual_ms,omitempty" example:"41000"`
	LongestMS   int64  `json:"longest_ms,omitempty" example:"92000"`
	// Missed is planned runs that did not start, of Planned.
	Missed  int `json:"missed,omitempty" example:"4"`
	Planned int `json:"planned,omitempty" example:"672"`
}

const (
	durationExpr = "NULLIF((r.metrics->>'duration_ms')::bigint, 0)"
	doneStates   = "('succeeded', 'approved')"
	otherStates  = "('succeeded', 'approved', 'failed', 'skipped_overlap')"

	totalsStmt = `SELECT COUNT(*), COUNT(*) FILTER (WHERE r.status = 'failed'), COUNT(*) FILTER (WHERE r.status = 'skipped_overlap'),
		percentile_cont(0.5) WITHIN GROUP (ORDER BY ` + durationExpr + `) FILTER (WHERE r.finished_at IS NOT NULL),
		percentile_cont(0.95) WITHIN GROUP (ORDER BY ` + durationExpr + `) FILTER (WHERE r.finished_at IS NOT NULL)
		FROM script_runs r WHERE r.created_at >= $1 AND r.created_at < $2`

	openStmt = `SELECT COUNT(*) FILTER (WHERE status = 'running'), COUNT(*) FILTER (WHERE status = 'pending')
		FROM script_runs WHERE status IN ('running', 'pending')`

	stepsStmt = `SELECT width_bucket(r.created_at, $1::timestamptz[]), COUNT(*) FILTER (WHERE r.status IN ` + doneStates + `),
		COUNT(*) FILTER (WHERE r.status = 'skipped_overlap'), COUNT(*) FILTER (WHERE r.status NOT IN ` + otherStates + `),
		COUNT(*) FILTER (WHERE r.status = 'failed')
		FROM script_runs r WHERE r.created_at >= $2 AND r.created_at < $3 GROUP BY 1`

	// partsStmt is each automation of the time once, with everything the
	// tables under the chart order by; the 20 first of each order.
	partsStmt = `WITH part AS (
		SELECT r.script_id, COUNT(*) AS runs, COUNT(*) FILTER (WHERE r.status = 'failed') AS failed,
		       COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY ` + durationExpr + `) FILTER (WHERE r.finished_at IS NOT NULL), 0)::bigint AS usual,
		       COALESCE(MAX(` + durationExpr + `), 0) AS longest
		  FROM script_runs r WHERE r.created_at >= $1 AND r.created_at < $2 GROUP BY 1),
		ranked AS (SELECT *, row_number() OVER (ORDER BY failed DESC, runs, script_id) AS by_failed,
		       row_number() OVER (ORDER BY runs DESC, script_id) AS by_runs, row_number() OVER (ORDER BY usual DESC, script_id) AS by_time FROM part)
		SELECT s.id::text, s.name, s.display_name, p.runs, p.failed, p.usual, p.longest, p.by_failed, p.by_runs, p.by_time
		  FROM ranked p JOIN scripts s ON s.id = p.script_id WHERE least(by_failed, by_runs, by_time) <= 20`

	missedStmt = `SELECT s.id::text, s.name, s.display_name, SUM(m.fires),
		       SUM(m.fires) + (SELECT COUNT(*) FROM script_runs r WHERE r.script_id = s.id AND r.schedule_id IS NOT NULL
		                          AND r.failure_cause <> 'refused' AND r.created_at >= $1 AND r.created_at < $2)
		  FROM script_missed_fires m JOIN script_schedules c ON c.id = m.schedule_id JOIN scripts s ON s.id = c.script_id
		 WHERE m.hour >= date_trunc('hour', $1::timestamptz) AND m.hour < $2 GROUP BY s.id ORDER BY 4 DESC, 2 LIMIT 20`

	maxParts = 20
)

type numbers struct{ db *sql.DB }

// Mount serves the numbers behind the administrators' sign-in.
func Mount(mux *http.ServeMux, prefix string, wrap func(http.Handler) http.Handler, db *sql.DB) {
	n := &numbers{db: db}
	mux.Handle("GET "+prefix+"/scripts/runs/numbers", wrap(http.HandlerFunc(n.answer)))
}

// answer says how the runs of a time went.
//
// @Summary      How the runs of all automations went
// @Description  For administrators: the runs of a time (at: 1h, 24h, 7d, 30d or days such as 2026-12-01..2026-12-05, in the time zone tz), the same numbers of the time before, one entry for each bar of the chart, and the automations that failed most often, ran most, took longest, or whose planned runs did not start. Skipped and failed runs are counted apart.
// @Tags         Scripts
// @Produce      json
// @Param        at  query  string  false  "The time (7d)"
// @Param        tz  query  string  false  "Time zone of the days"
// @Success      200  {object}  Numbers
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/scripts/runs/numbers [get]
func (n *numbers) answer(w http.ResponseWriter, r *http.Request) {
	p, err := period.Read(r, "7d", time.Now(), "1h", "24h", "7d", "30d")
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := n.of(r.Context(), p)
	if err != nil {
		reqlog.Failed(r, "runs: counting failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The numbers could not be loaded. Try again.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// atOnce is how many statements of one answer run at the same time.
const atOnce = 3

func (n *numbers) of(ctx context.Context, p period.Period) (*Numbers, error) {
	out := &Numbers{Period: p}
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(atOnce)
	g.Go(func() (err error) { out.Now, err = n.totals(ctx, p.From, p.To); return err })
	g.Go(func() (err error) { out.Before, err = n.totals(ctx, p.BeforeFrom, p.BeforeTo); return err })
	g.Go(func() error { return n.db.QueryRowContext(ctx, openStmt).Scan(&out.Running, &out.Queued) })
	g.Go(func() (err error) { out.Steps, err = n.steps(ctx, p); return err })
	g.Go(func() error { return n.parts(ctx, p, out) })
	g.Go(func() error { return n.missed(ctx, p, out) })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("counting the runs: %w", err)
	}
	return out, nil
}

func (n *numbers) totals(ctx context.Context, from, to time.Time) (Totals, error) {
	var t Totals
	var usual, most sql.NullFloat64
	if err := n.db.QueryRowContext(ctx, totalsStmt, from, to).Scan(&t.Runs, &t.Failed, &t.Skipped, &usual, &most); err != nil {
		return t, fmt.Errorf("the totals: %w", err)
	}
	if usual.Valid && most.Valid {
		u, m := int64(usual.Float64), int64(most.Float64)
		t.UsualMS, t.MostMS = &u, &m
	}
	return t, nil
}

func (n *numbers) steps(ctx context.Context, p period.Period) ([]Step, error) {
	out := make([]Step, len(p.Starts))
	for i, at := range p.Starts {
		out[i].Start = at.UTC()
	}
	return out, eachrow.Do(ctx, n.db, eachrow.Query{What: "the steps", SQL: stepsStmt, Args: []any{pq.Array(p.Starts), p.From, p.To}}, func(rows *sql.Rows) error {
		var at int
		var s Step
		if err := rows.Scan(&at, &s.Done, &s.Skipped, &s.Other, &s.Failed); err != nil {
			return fmt.Errorf("a step: %w", err)
		}
		if at >= 1 && at <= len(out) {
			s.Start = out[at-1].Start
			out[at-1] = s
		}
		return nil
	})
}

func (n *numbers) parts(ctx context.Context, p period.Period, out *Numbers) error {
	var failed, most, long [maxParts]*Part
	err := eachrow.Do(ctx, n.db, eachrow.Query{What: "the automations", SQL: partsStmt, Args: []any{p.From, p.To}}, func(rows *sql.Rows) error {
		var one Part
		var byFailed, byRuns, byTime int
		if err := rows.Scan(&one.ID, &one.Name, &one.DisplayName, &one.Runs, &one.Failed, &one.UsualMS, &one.LongestMS, &byFailed, &byRuns, &byTime); err != nil {
			return fmt.Errorf("an automation: %w", err)
		}
		if byFailed <= maxParts && one.Failed > 0 {
			failed[byFailed-1] = &one
		}
		if byRuns <= maxParts {
			most[byRuns-1] = &one
		}
		if byTime <= maxParts && one.UsualMS > 0 {
			long[byTime-1] = &one
		}
		return nil
	})
	out.FailedMost, out.MostRuns, out.Longest = filled(failed), filled(most), filled(long)
	return err
}

func filled(all [maxParts]*Part) []Part {
	out := []Part{}
	for _, p := range all {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out
}

func (n *numbers) missed(ctx context.Context, p period.Period, out *Numbers) error {
	out.Missed = []Part{}
	return eachrow.Do(ctx, n.db, eachrow.Query{What: "missed runs", SQL: missedStmt, Args: []any{p.From, p.To}}, func(rows *sql.Rows) error {
		var one Part
		if err := rows.Scan(&one.ID, &one.Name, &one.DisplayName, &one.Missed, &one.Planned); err != nil {
			return fmt.Errorf("missed runs: %w", err)
		}
		out.Missed = append(out.Missed, one)
		return nil
	})
}
