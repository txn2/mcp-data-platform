package autolist

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// How an automation is doing, as the list filters by it.
const (
	StateOff        = "off"
	StateOutdated   = "outdated"
	StateLibrary    = "library"
	StateCannotRun  = "cannot_run"
	StatePaused     = "paused"
	StateRunning    = "running"
	StateWaiting    = "waiting"
	StateNoResponse = "not_responding"
	StateFailed     = "failed"
	StateWorking    = "working"
)

var states = []string{
	StateWorking, StateFailed, StateCannotRun, StateRunning, StateWaiting, StateNoResponse, StatePaused, StateOff, StateOutdated, StateLibrary,
}

// What the "show" filter takes.
const (
	showYours     = "yours"
	showAttention = "attention"
)

// from is each automation with its newest run, its newest finished one and what
// its schedules say together.
const from = `scripts s
	LEFT JOIN LATERAL (SELECT r.id, r.status, r.trigger_kind, r.version, r.created_at, r.started_at, r.finished_at, r.error, r.failure_cause,
	                          r.locked_until, COALESCE(r.heartbeat_at, r.claimed_at, r.started_at) AS seen_at, r.looked_at, r.looked_by
	                     FROM script_runs r WHERE r.script_id = s.id ORDER BY r.created_at DESC, r.id DESC LIMIT 1) lr ON TRUE
	LEFT JOIN LATERAL (SELECT r.id, r.status, r.looked_at FROM script_runs r
	                    WHERE r.script_id = s.id AND r.status IN ('succeeded', 'failed')
	                    ORDER BY r.created_at DESC, r.id DESC LIMIT 1) lf ON TRUE
	LEFT JOIN LATERAL (SELECT COUNT(*) AS n, COALESCE(BOOL_OR(c.enabled), FALSE) AS some_on,
	                          MIN(c.next_run_at) FILTER (WHERE c.enabled) AS next_run_at
	                     FROM script_schedules c WHERE c.script_id = s.id) sc ON TRUE`

const (
	live         = "(s.enabled AND s.status = 'active' AND NOT s.library)"
	unresponsive = `(lr.status = 'running' AND (lr.locked_until IS NULL OR lr.locked_until < NOW() OR lr.seen_at < NOW() - INTERVAL '30 seconds'))`

	// stateExpr takes the ids of the automations that cannot run.
	stateExpr = `CASE WHEN NOT s.enabled THEN '` + StateOff + `' WHEN s.status <> 'active' THEN '` + StateOutdated + `'
		WHEN s.library THEN '` + StateLibrary + `' WHEN s.id = ANY(?::uuid[]) THEN '` + StateCannotRun + `'
		WHEN sc.n > 0 AND NOT sc.some_on THEN '` + StatePaused + `' WHEN ` + unresponsive + ` THEN '` + StateNoResponse + `'
		WHEN lr.status IN ('running', 'pending') THEN '` + StateRunning + `' WHEN lr.status = 'waiting' THEN '` + StateWaiting + `'
		WHEN lf.status = 'failed' THEN '` + StateFailed + `' ELSE '` + StateWorking + `' END`

	// attentionExpr takes the same ids: it cannot run, or its newest finished
	// run failed and nobody has looked at it (#3170).
	attentionExpr = `(` + live + ` AND (s.id = ANY(?::uuid[]) OR COALESCE(lf.status = 'failed' AND lf.looked_at IS NULL, FALSE)
		OR COALESCE(` + unresponsive + `, FALSE)))`

	startsExpr = `(SELECT COALESCE(NULLIF(ARRAY_AGG(DISTINCT h.type), ARRAY[NULL]::text[]), ARRAY[CASE WHEN s.library THEN 'library' ELSE 'none' END])
	                 FROM script_handlers h WHERE h.script_id = s.id)`

	// behindExpr is that the automation loads the named library at an older
	// version than its newest.
	behindExpr = `EXISTS (SELECT 1 FROM unnest(s.library_loads) l JOIN scripts lib ON lib.library AND lib.name = split_part(l, '@', 1)
		WHERE lib.name = ANY(?::text[]) AND split_part(l, '@', 2)::int < lib.version)`
	// projectNames is searched as far as the caller opens the projects.
	projectsExpr = `EXISTS (SELECT 1 FROM project_links pl JOIN projects p ON p.id = pl.project_id
		WHERE pl.kind = 'automation' AND pl.item_id = s.id::text AND pl.project_id = ANY(?::text[]) AND `
)

// scope is who asks and what was found out for them before the list is read.
type scope struct {
	email     string
	admin     bool
	cannotRun []string
	projects  *linkfilter.Projects
	attrs     sq.Sqlizer
	// attentionFirst puts those that need attention before the others,
	// whatever the order (#3666).
	attentionFirst bool
}

// list is the automations as one caller filters them. Everyone signed in sees
// every automation (#1866), and only the projects they open.
func (s scope) list() listquery.SQL {
	broken := func() any { return pq.Array(s.cannotRun) }
	return listquery.SQL{
		From: from, Reach: s.attrs, Interpreted: true, First: s.first(),
		Search: func(text string) sq.Sqlizer {
			words := strings.Fields(text)
			and := make(sq.And, 0, len(words))
			for _, word := range words {
				and = append(and, sq.Or{
					listquery.Contains(word, "s.display_name", "s.name", "s.category", "array_to_string(s.tags, ' ')", "s.owner_email", personName),
					sq.ConcatExpr(sq.Expr(projectsExpr, pq.Array(s.projects.IDs())), listquery.Contains(word, "p.name"), ")"),
				})
			}
			return and
		},
		Best: func(text string) sq.Sqlizer {
			return sq.Expr("CASE WHEN lower(COALESCE(NULLIF(s.display_name, ''), s.name)) LIKE lower(?) || '%' THEN 0 ELSE 1 END", text)
		},
		Filters: map[string]listquery.Filter{
			"started_by": {Column: startsExpr, Array: true},
			"owner":      {Column: "lower(s.owner_email)"},
			"automation": {Match: func(v []string) (sq.Sqlizer, error) { return sq.Expr("s.id::text = ANY(?::text[])", pq.Array(v)), nil }},
			"category":   {Column: "s.category"},
			"tag":        {Column: "CASE WHEN cardinality(s.tags) = 0 THEN ARRAY[''] ELSE s.tags END", Array: true},
			"state": {Fixed: states, Match: func(v []string) (sq.Sqlizer, error) {
				return sq.Expr("("+stateExpr+") = ANY(?::text[])", broken(), pq.Array(v)), nil
			}},
			"show": {Fixed: []string{showYours, showAttention}, Match: func(v []string) (sq.Sqlizer, error) {
				or := sq.Or{}
				for _, show := range v {
					switch show {
					case showYours:
						or = append(or, sq.Expr("lower(s.owner_email) = lower(?) AND ? <> ''", s.email, s.email))
					case showAttention:
						or = append(or, sq.Expr(attentionExpr, broken()))
					default:
						return nil, &listquery.RefusedError{Msg: "show is yours or attention"}
					}
				}
				return or, nil
			}},
			"behind_on":              {Match: func(v []string) (sq.Sqlizer, error) { return sq.Expr(behindExpr, pq.Array(v)), nil }},
			linkfilter.ProjectFilter: s.projects.Filter(),
		},
		Sorts: map[string]string{
			"name": sortName, "owner": "lower(COALESCE(NULLIF(trim(" + personName + "), ''), s.owner_email))", "updated": "s.updated_at", "created": "s.created_at",
			"next_run": "CASE WHEN " + live + " THEN sc.next_run_at END", "last_run": "lr.created_at", "category": "NULLIF(lower(s.category), '')",
		},
		Default: sortName, Tie: "s.id",
	}
}

// first is what stands before every order, nil for nothing.
func (s scope) first() sq.Sqlizer {
	if !s.attentionFirst {
		return nil
	}
	return sq.Expr(attentionExpr, pq.Array(s.cannotRun))
}

const (
	sortName   = "lower(COALESCE(NULLIF(s.display_name, ''), s.name))"
	personName = "(SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.email = lower(s.owner_email))"
)

// row is one automation as the statement reads it.
type row struct {
	item    Item
	loads   []string
	lastRun struct {
		id, status, trigger, errText, cause, lookedBy sql.NullString
		created, started, finished, looked            sql.NullTime
		version                                       sql.NullInt64
	}
}

func (s scope) rows(ctx context.Context, db *sql.DB, req listquery.Request) ([]row, error) {
	q, err := s.list().Rows(req, "s.id::text", "s.name", "s.display_name", "LEFT(s.description, 300)", "s.owner_email", "s.category", "s.tags",
		"s.is_form", "s.library", "s.superseded_by", "s.version", "s.created_at", "s.updated_at", "s.library_loads",
		"CASE WHEN "+live+" THEN sc.next_run_at END",
		"lr.id", "lr.status", "lr.trigger_kind", "lr.version", "RIGHT(lr.error, 8000)", "lr.failure_cause", "lr.created_at", "lr.started_at",
		"lr.finished_at", "lr.looked_at", "lr.looked_by", "CASE WHEN lf.status = 'failed' AND lf.looked_at IS NULL THEN lf.id ELSE '' END")
	if err != nil {
		return nil, err
	}
	q = q.Column(sq.Expr("("+stateExpr+")", pq.Array(s.cannotRun))).Column(sq.Expr(attentionExpr, pq.Array(s.cannotRun)))
	rows, err := q.RunWith(db).QueryContext(ctx)
	if err != nil {
		return nil, wrap("the automations", err)
	}
	defer func() { _ = rows.Close() }()
	out := []row{}
	for rows.Next() {
		var a row
		i, l := &a.item, &a.lastRun
		var next sql.NullTime
		if err := rows.Scan(&i.ID, &i.Name, &i.DisplayName, &i.Description, &i.Owner, &i.Category, pq.Array(&i.Tags), &i.Form, &i.Library,
			&i.SupersededBy, &i.Version, &i.CreatedAt, &i.UpdatedAt, pq.Array(&a.loads), &next,
			&l.id, &l.status, &l.trigger, &l.version, &l.errText, &l.cause, &l.created, &l.started, &l.finished, &l.looked, &l.lookedBy, &i.FailedRunID,
			&i.State, &i.Attention); err != nil {
			return nil, wrap("an automation", err)
		}
		i.NextRunAt = stamp(next)
		i.LastRun = a.run(s.admin)
		out = append(out, a)
	}
	return out, wrap("the automations", rows.Err())
}

func stamp(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	at := t.Time.UTC()
	return &at
}

// scopeOf reads what the caller's filters need.
func (a *api) scopeOf(ctx context.Context, r *http.Request, c *Caller) (scope, map[string]string, error) {
	s := scope{email: c.Email, admin: c.Admin, cannotRun: []string{}}
	switch r.URL.Query().Get("first") {
	case "":
	case showAttention:
		s.attentionFirst = true
	default:
		return s, nil, &listquery.RefusedError{Msg: "first is attention"}
	}
	problems, err := a.Problems(ctx, nil)
	if err != nil {
		return s, nil, wrap("what cannot run", err)
	}
	reasons := map[string]string{}
	for _, p := range problems {
		if _, known := reasons[p.Script]; !known {
			reasons[p.Script] = p.Reason
			s.cannotRun = append(s.cannotRun, p.Script)
		}
	}
	if s.projects, err = linkfilter.ProjectsOf(ctx, linkfilter.KindAutomation, "s.id::text"); err != nil {
		return s, nil, err
	}
	s.attrs, err = linkfilter.Attributed(ctx, r, linkfilter.KindAutomation, "s.id::text")
	return s, reasons, err
}
