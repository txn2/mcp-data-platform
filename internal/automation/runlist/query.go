package runlist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/automation/runfact"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// What became of a run, as the pages name it.
const (
	Done          = "done"
	Failed        = "failed"
	Refused       = "refused"
	NotResponding = "not_responding"
	Running       = "running"
	Queued        = "queued"
	Waiting       = "waiting"
	Skipped       = "skipped"
	Stopped       = "stopped"
)

// said is the words a person searches a result or a start by.
var (
	saidResult = map[string]string{
		Done: "done", Failed: "failed", Refused: "refused", NotResponding: "not responding", Running: "running", Queued: "waiting to start",
		Waiting: "waiting for approval", Skipped: "skipped", Stopped: "stopped", runwait.StatusApproved: "approved",
		runwait.StatusDeclined: "declined", runwait.StatusWithdrawn: "withdrawn", runwait.StatusExpired: "expired",
	}
	saidStart = map[string]string{
		script.TriggerSchedule: "schedule", runstate.TriggerEvent: "webhook", runstate.TriggerData: "data event", runstate.TriggerProject: "project event", runstate.TriggerWatch: "watch",
		runstate.TriggerIntegration: "integration", script.TriggerPortal: "by hand", script.TriggerTool: "ai assistant",
		runwait.TriggerApproval: "approval",
	}
)

const (
	// from is every run, with when its automation last worked.
	from = `scripts s
	LEFT JOIN LATERAL (SELECT w.created_at FROM script_runs w WHERE w.script_id = s.id AND w.status = 'succeeded'
	                    ORDER BY w.created_at DESC LIMIT 1) good ON TRUE
	JOIN script_runs r ON r.script_id = s.id`

	unresponsive = `(r.status = 'running' AND (r.locked_until IS NULL OR r.locked_until < NOW()
		OR COALESCE(r.heartbeat_at, r.claimed_at, r.started_at) < NOW() - INTERVAL '30 seconds'))`

	resultExpr = `CASE r.status WHEN 'succeeded' THEN 'done' WHEN 'failed' THEN CASE WHEN r.failure_cause = 'refused' THEN 'refused' ELSE 'failed' END
		WHEN 'running' THEN CASE WHEN ` + unresponsive + ` THEN 'not_responding' ELSE 'running' END
		WHEN 'pending' THEN 'queued' WHEN 'skipped_overlap' THEN 'skipped' WHEN 'canceled' THEN 'stopped' ELSE r.status END`

	// attention is a failure of an automation that has not worked since, and
	// that nobody has looked at.
	attention = `(r.status = 'failed' AND r.looked_at IS NULL AND (good.created_at IS NULL OR good.created_at < r.created_at))`

	// notAdminsOnly is runstate.AdminsOnly, turned around.
	notAdminsOnly = `r.trigger_kind NOT IN ('` + runstate.TriggerWatch + `', '` + runstate.TriggerIntegration + `')`

	// ofNamed is the runs of the automations a condition finds, looked up once
	// for the statement and not once for each run.
	ofNamed = `r.script_id IN (SELECT z.id FROM scripts z LEFT JOIN users u ON u.email = lower(z.owner_email) WHERE `
)

// What the "show" filter takes.
const (
	showAttention = "attention"
	showOpen      = "running"
	showApprove   = "to_approve"
)

// list is every run, or those of one automation. Everyone signed in sees that
// and how an automation ran (#1866).
func list(scriptID string, admin bool) listquery.SQL {
	reach := sq.Expr("TRUE")
	if scriptID != "" {
		reach = sq.Expr("r.script_id = ?::uuid", scriptID)
	}
	l := listquery.SQL{
		From: from, Reach: reach, Interpreted: true, Search: search(admin),
		Filters: map[string]listquery.Filter{
			"result":     {Column: resultExpr},
			"started_by": {Column: "r.trigger_kind"},
			"when":       {Time: "r.created_at"},
			"handler":    {Match: startedBy},
			"show": {Fixed: []string{showAttention, showOpen, showApprove}, Match: func(v []string) (sq.Sqlizer, error) {
				or := sq.Or{}
				for _, show := range v {
					cond, ok := map[string]string{
						showAttention: attention, showOpen: "r.status IN ('running', 'pending')", showApprove: "r.status = 'waiting'",
					}[show]
					if !ok {
						return nil, &listquery.RefusedError{Msg: "show is attention, running or to_approve"}
					}
					or = append(or, sq.Expr(cond))
				}
				return or, nil
			}},
		},
		Sorts: map[string]string{
			"started": "r.created_at", "took": "NULLIF((r.metrics->>'duration_ms')::bigint, 0)", "result": resultExpr,
			"files": "jsonb_array_length(r.outputs)", "version": "r.version", "owner": "lower(COALESCE(NULLIF(trim((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.email = lower(s.owner_email))), ''), s.owner_email))",
			"name": "lower(COALESCE(NULLIF(s.display_name, ''), s.name))",
		},
		Default: "r.created_at DESC", Tie: "r.id",
	}
	if scriptID == "" {
		l.Filters["automation"] = listquery.Filter{Column: "r.script_id::text"}
		l.Filters["hide"] = listquery.Filter{Match: func(v []string) (sq.Sqlizer, error) {
			return sq.Expr("NOT (r.script_id::text = ANY(?::text[]))", pq.Array(v)), nil
		}}
		l.Filters["owner"] = listquery.Filter{Column: "lower(s.owner_email)"}
	}
	return l
}

// startedBy are the runs that a handler started, by its id (#3409). Its
// handlers are counted on the page of an automation, not here.
func startedBy(values []string) (sq.Sqlizer, error) {
	or := sq.Or{}
	for _, id := range values {
		if uuid.Validate(id) != nil {
			return nil, &listquery.RefusedError{Msg: "handler is the id of a handler"}
		}
		or = append(or, sq.Expr(`r.schedule_id = ?::uuid`, id), sq.Expr(`r.call_handler_id = ?::uuid`, id),
			sq.Expr(`(r.data_handlers @> ARRAY[?::uuid] AND r.script_id = (SELECT d.script_id FROM script_data_handlers d WHERE d.id = ?::uuid))`, id, id),
			sq.Expr(`r.id IN (SELECT p.run_id FROM script_project_runs p WHERE p.handler_id = ?::uuid)`, id),
			sq.Expr(`(r.trigger_kind = 'event' AND EXISTS (SELECT 1 FROM script_webhook_handlers h WHERE h.id = ?::uuid AND h.script_id = r.script_id
				AND h.source = r.event_source AND h.environment = r.environment))`, id))
	}
	return or, nil
}

// search looks for every word in what the list shows to the reader: an error
// that they may not read finds nothing.
func search(admin bool) func(string) sq.Sqlizer {
	return func(text string) sq.Sqlizer {
		words := strings.Fields(text)
		and := make(sq.And, 0, len(words))
		for _, word := range words {
			and = append(and, sq.Or{
				sq.ConcatExpr(ofNamed, listquery.Owned(word, []listquery.Owner{{Address: "z.owner_email", Name: "u.first_name || ' ' || u.last_name"}}, "z.display_name", "z.name"), ")"),
				sq.And{sq.Expr("(? OR "+notAdminsOnly+")", admin), listquery.Contains(word, "r.error")},
				sq.Expr("("+resultExpr+") = ANY(?::text[])", pq.Array(named(saidResult, word))),
				sq.Expr("r.trigger_kind = ANY(?::text[])", pq.Array(named(saidStart, word))),
			})
		}
		return and
	}
}

func named(words map[string]string, part string) []string {
	out := []string{}
	for value, said := range words {
		if strings.Contains(said, strings.ToLower(part)) {
			out = append(out, value)
		}
	}
	slices.Sort(out)
	return out
}

// full is that the caller reads all of a run: an administrator, and of a run
// whose input is not another person's, the owner and who asked for it.
func full(c *Caller) sq.Sqlizer {
	return sq.Expr("(? OR ("+notAdminsOnly+" AND ? <> '' AND (s.owner_email = ? OR r.requested_by = ?)))",
		c.Admin, c.Email, c.Email, c.Email)
}

func rows(ctx context.Context, db *sql.DB, l listquery.SQL, req listquery.Request, c *Caller) ([]Item, error) {
	q, err := l.Rows(req, "r.id", "s.id::text", "s.name", "s.display_name", "s.owner_email", resultExpr, "r.trigger_kind", "r.version", "r.environment",
		"r.created_at", "r.started_at", "r.finished_at", "COALESCE((r.metrics->>'duration_ms')::bigint, 0)", "RIGHT(r.error, 8000)", "r.failure_cause",
		"jsonb_array_length(r.outputs)", "good.created_at > r.created_at", attention, "r.looked_at", "r.looked_by", "r.cancel_requested_at IS NOT NULL",
		"r.progress_message", "r.progress_done", "r.progress_total", "COALESCE(r.request_id, '')", "COALESCE(r.continues_run_id, '')",
		"r.schedule_id::text", "(SELECT f.fires FROM script_schedule_refusals f WHERE f.run_id = r.id)")
	if err != nil {
		return nil, err
	}
	out := []Item{}
	err = l.Read(ctx, db, q.Column(full(c)), func(rows *sql.Rows) error {
		it, err := scan(rows, c)
		if err == nil {
			out = append(out, it)
		}
		return err
	})
	return out, err
}

func scan(rows *sql.Rows, c *Caller) (Item, error) {
	var (
		it                         Item
		created                    time.Time
		started, finished, looked  sql.NullTime
		text, cause, says, request string
		done, total                sql.NullInt64
		again                      sql.NullBool
		schedule                   sql.NullString
		fires                      sql.NullInt64
		stopping                   bool
	)
	a := &it.Automation
	if err := rows.Scan(&it.ID, &a.ID, &a.Name, &a.DisplayName, &a.Owner, &it.Result, &it.StartedBy, &it.Version, &it.Environment,
		&created, &started, &finished, &it.DurationMS, &text, &cause, &it.Files, &again, &it.Attention, &looked, &it.LookedBy, &stopping,
		&says, &done, &total, &request, &it.ContinuesRunID, &schedule, &fires, &it.CanOpen); err != nil {
		return it, fmt.Errorf("reading a run: %w", err)
	}
	it.CreatedAt, it.StartedAt, it.FinishedAt, it.LookedAt = created.UTC(), stamp(started), stamp(finished), stamp(looked)
	it.ScheduleID, it.Fires = schedule.String, int(fires.Int64)
	it.CanChange = c.Admin || (a.Owner != "" && a.Owner == c.Email)
	switch it.Result {
	case Failed, Refused:
		f := runfact.For(c.Admin, it.StartedBy, cause, text)
		it.Failure, it.WorksAgain = &f, again.Bool
	case Running, NotResponding:
		it.Stopping = stopping
	case Queued:
	default:
		if !runfact.ReadsError(c.Admin, it.StartedBy) {
			text = ""
		}
		it.Note = note(it.Result, text)
	}
	if it.CanOpen {
		it.RequestID = request
		it.Progress = progress(says, done, total)
	}
	return it, nil
}

// progress is what a run says of how far it is, nil when it says nothing.
func progress(says string, done, total sql.NullInt64) *Progress {
	if says == "" {
		return nil
	}
	return &Progress{Message: says, Done: done.Int64, Total: total.Int64}
}

// note is what a run that did not fail came to.
func note(result, text string) string {
	if said := runwait.AnsweredText(result, nil); said != "" {
		return said
	}
	return runfact.Message(text)
}

func stamp(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	at := t.Time.UTC()
	return &at
}

// names is the automations of the ids, for a filter's values.
func names(ctx context.Context, db *sql.DB, ids []string) (map[string]string, error) {
	out := map[string]string{}
	rows, err := db.QueryContext(ctx, `SELECT id::text, COALESCE(NULLIF(display_name, ''), name) FROM scripts WHERE id::text = ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("naming the automations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("naming an automation: %w", err)
		}
		out[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("naming the automations: %w", err)
	}
	return out, nil
}

// Figures is how the runs that match went. A run that is not over, and one that
// never started, takes no time.
type Figures struct {
	Runs   int `json:"runs" example:"120"`
	Worked int `json:"worked" example:"117"`
	Failed int `json:"failed" example:"3"`
	// UsualMS is the time half of them took or less, absent when none took any.
	UsualMS *int64 `json:"usual_ms,omitempty" example:"41000"`
}

func figures(ctx context.Context, db *sql.DB, l listquery.SQL, req listquery.Request) (Figures, error) {
	var f Figures
	var usual sql.NullFloat64
	req.Page, req.PerPage, req.Sort = 1, 1, ""
	bare := l
	bare.Default, bare.Tie, bare.Best = "", "", nil
	q, err := bare.Rows(req, "COUNT(*)", "COUNT(*) FILTER (WHERE r.status = 'succeeded')", "COUNT(*) FILTER (WHERE r.status = 'failed')",
		`percentile_cont(0.5) WITHIN GROUP (ORDER BY (r.metrics->>'duration_ms')::bigint)
			FILTER (WHERE r.finished_at IS NOT NULL AND (r.metrics->>'duration_ms')::bigint > 0)`)
	if err != nil {
		return f, err
	}
	if err := l.Read(ctx, db, q, func(rows *sql.Rows) error { return rows.Scan(&f.Runs, &f.Worked, &f.Failed, &usual) }); err != nil {
		return f, err
	}
	if usual.Valid {
		ms := int64(usual.Float64)
		f.UsualMS = &ms
	}
	return f, nil
}

func missing(err error) bool { return errors.Is(err, sql.ErrNoRows) }
