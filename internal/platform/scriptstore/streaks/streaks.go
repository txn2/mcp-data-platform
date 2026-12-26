// Package streaks reads how many runs in a row each script has failed and what
// its newest run is doing (#1934, #1935, #2135), which is what says an
// automation is failing.
package streaks

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Cause is the cause a result is recorded with: its own, or the
// script's for a failure that names none, since every failure that reaches
// the interpreter and is not classified otherwise is the script's. A result
// that did not fail records none.
func Cause(r script.RunResult) string {
	if r.Status != script.RunStatusFailed {
		return ""
	}
	if r.Cause == "" {
		return runstate.CauseScript
	}
	return r.Cause
}

// streakWindow bounds how many finished runs per script a streak is read
// from. A streak longer than this is reported as this long, which is already
// past every threshold anything acts on.
const streakWindow = 20

// failureStreaksQuery reads, for each script, its newest finished runs in
// order with the last line of each one's error, and the finish time of its
// newest success, which may lie outside the window. A failed run somebody
// looked at (#3170) ends the streak as a success does. The last line of a failed
// run's error is what names the failure: the lines above it are the backtrace.
const failureStreaksQuery = `
	SELECT script_id, id, version, status, looked, failure_cause, trigger_kind, finished_at, last_line, last_success, checkpoint
	  FROM (SELECT script_id, id, version, status, looked_at IS NOT NULL AS looked, failure_cause, trigger_kind, finished_at,
	               CASE WHEN state_checkpoint THEN state_written END AS checkpoint,
	               substring(rtrim(error, E'\n') from '[^\n]*$') AS last_line,
	               max(finished_at) FILTER (WHERE status = 'succeeded') OVER (PARTITION BY script_id) AS last_success,
	               row_number() OVER (PARTITION BY script_id ORDER BY created_at DESC, id DESC) AS rn
	          FROM script_runs
	         WHERE script_id = ANY($1) AND status IN ('succeeded', 'failed')) r
	 WHERE rn <= $2
	 ORDER BY script_id, rn`

// Read reads each script's failure streak in one query.
func Read(ctx context.Context, db *sql.DB, scriptIDs []string) (map[string]runstate.FailureStreak, error) {
	out := map[string]runstate.FailureStreak{}
	if len(scriptIDs) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, failureStreaksQuery, pq.Array(scriptIDs), streakWindow)
	if err != nil {
		return nil, fmt.Errorf("read script failure streaks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	counting := map[string]*streakCount{}
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		c, seen := counting[r.scriptID]
		if !seen {
			c = &streakCount{}
			c.streak.LastSuccessAt = utc(r.lastSuccess)
			counting[r.scriptID] = c
		}
		c.add(r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate script failure streaks: %w", err)
	}
	for id, c := range counting {
		out[id] = c.streak
	}
	return out, attachLatestRuns(ctx, db, scriptIDs, out)
}

// scanRow reads one row of failureStreaksQuery.
func scanRow(rows *sql.Rows) (streakRow, error) {
	var (
		r          streakRow
		line       sql.NullString
		checkpoint []byte
	)
	if err := rows.Scan(&r.scriptID, &r.runID, &r.version, &r.status, &r.looked, &r.cause, &r.trigger, &r.finished, &line, &r.lastSuccess, &checkpoint); err != nil {
		return r, fmt.Errorf("scan script failure streak: %w", err)
	}
	r.line = line.String
	if len(checkpoint) > 0 {
		if err := json.Unmarshal(checkpoint, &r.checkpoint); err != nil {
			return r, fmt.Errorf("decode script run checkpoint: %w", err)
		}
	}
	return r, nil
}

// utc is a time the database may not hold, nil when it does not.
func utc(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	at := t.Time.UTC()
	return &at
}

// latestRunsQuery reads each script's newest run whatever its status, by the
// order the streak reads finished runs in, off idx_script_runs_script.
const latestRunsQuery = `
	SELECT DISTINCT ON (script_id) script_id, id, status, created_at, started_at
	  FROM script_runs
	 WHERE script_id = ANY($1)
	 ORDER BY script_id, created_at DESC, id DESC`

// attachLatestRuns sets Latest on every streak in out from each script's
// newest run (#2135). A script with no finished run has no streak, and is
// left absent as FailureStreakReader says.
func attachLatestRuns(ctx context.Context, db *sql.DB, scriptIDs []string, out map[string]runstate.FailureStreak) error {
	if len(out) == 0 {
		return nil
	}
	rows, err := db.QueryContext(ctx, latestRunsQuery, pq.Array(scriptIDs))
	if err != nil {
		return fmt.Errorf("read latest script runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id      string
			latest  runstate.LatestRun
			started sql.NullTime
		)
		if err := rows.Scan(&id, &latest.ID, &latest.Status, &latest.CreatedAt, &started); err != nil {
			return fmt.Errorf("scan latest script run: %w", err)
		}
		st, ok := out[id]
		if !ok {
			continue
		}
		latest.CreatedAt = latest.CreatedAt.UTC()
		latest.StartedAt = utc(started)
		st.Latest = &latest
		out[id] = st
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate latest script runs: %w", err)
	}
	return nil
}

// streakCount reads one script's finished runs, newest first, into its
// streak. The streak ends at the first success, or the first failure somebody
// looked at (#3170); the same-error count ends at
// the first failure that ended differently.
type streakCount struct {
	streak           runstate.FailureStreak
	ended, sameEnded bool
}

// streakRow is one finished run as the streak query reads it.
type streakRow struct {
	scriptID, runID, status, cause, trigger, line string
	version                                       int
	looked                                        bool
	// finished is when the run ended, lastSuccess when the script's newest
	// success did.
	finished, lastSuccess sql.NullTime
	// checkpoint is the state a run committed from its last checkpoint,
	// nil when it committed none (#2003).
	checkpoint map[string]any
}

func (c *streakCount) add(r streakRow) {
	if c.ended {
		return
	}
	if r.status != script.RunStatusFailed || r.looked {
		c.ended = true
		return
	}
	if c.streak.Failed == 0 {
		c.streak.LastError, c.streak.LastFailedRunID = r.line, r.runID
		c.streak.LastFailedVersion, c.streak.LastCause = r.version, Cause(script.RunResult{Status: r.status, Cause: r.cause})
		c.streak.LastCheckpoint, c.streak.LastTrigger = r.checkpoint, r.trigger
		c.streak.LastFailedAt = utc(r.finished)
	}
	c.streak.Failed++
	if c.sameEnded || r.line != c.streak.LastError || runstate.AdminsOnly(r.trigger) != runstate.AdminsOnly(c.streak.LastTrigger) {
		c.sameEnded = true
		return
	}
	c.streak.SameError++
}
