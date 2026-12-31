package timeline

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
)

// row is one entry as the store reads it: references and numbers, named by the
// view.
type row struct {
	key, kind, action, actor string
	at                       time.Time
	agent                    bool
	project, item, subject   string
	// n and m are a release, a version or a count and the one it came from; from
	// and to are the words beside them. Of versions that make one line, m is how
	// many they are.
	n, m           int
	from, to, note string
	// ref is a work item's key and number, or the automation that saved a
	// version, and outcome how its last closing ended or what it is blocked by.
	ref, outcome string

	// line and what are a line's kind and what it is, on the Timeline page, and
	// versions the ones it stands for.
	line, what string
	versions   []byte

	// What is read after the rows of an answer, for those that are in it: a
	// comment, what an entry of a logbook holds, and the automation that did it.
	comment *discussed.Comment
	entry   *worklog.Entry
	by      *By
}

// statement starts a statement over v's items, i.
func statement(v *view) (a *change.Args, with string) {
	raw, _ := json.Marshal(v.items) // plain fields always encode
	a = &change.Args{Projects: v.ids(), Managed: v.managed(), Opens: v.opens, Discusses: v.discusses, SharedOnly: v.sharedOnly}
	return a, `WITH RECURSIVE i AS (SELECT * FROM jsonb_to_recordset(` + a.Add("items", string(raw)) + `::jsonb)
		AS x(kind text, item text, project text, key text, whole bool, envs text[], versions bool, newest int, uid uuid))`
}

// opens is every item and project the reader opens, as "<kind>/<id>".
func (v *view) opens() []string {
	refs := slices.AppendSeq([]string{}, maps.Keys(v.names))
	for id := range v.Opens {
		refs = append(refs, ref(KindProject, id))
	}
	slices.Sort(refs)
	return refs
}

func limit(a *change.Args, q *Query) string { return a.Add("limit", q.Limit) + "::int" }

// always is the condition every row meets.
const always = "TRUE"

// changes is the sources q asks for, merged, "" for none. A query of lines has
// the versions that make one line as one, and the column versions besides.
func (q *Query) changes(a *change.Args) string {
	single, versions := []string{}, []string{}
	for _, s := range change.Sources() {
		if !q.wants(s.Kind, s.Actions...) {
			continue
		}
		switch arm := s.SQL(a); {
		case arm == "":
		case q.lines && s.Versions:
			versions = append(versions, arm)
		default:
			single = append(single, arm)
		}
	}
	every, out := "*", []string{}
	if q.lines {
		every = "*, NULL::jsonb AS versions"
	}
	if len(single) > 0 {
		out = append(out, "SELECT "+every+q.kept(a, single))
	}
	if len(versions) > 0 {
		out = append(out, change.Lines(a, q.Zone, q.kept(a, versions)))
	}
	return strings.Join(out, " UNION ALL ")
}

// kept is the rows of arms that meet q's conditions, from FROM on.
func (q *Query) kept(a *change.Args, arms []string) string {
	cond := []string{always}
	if !q.From.IsZero() {
		cond = append(cond, "at >= "+a.Add("from", q.From)+"::timestamptz")
	}
	if !q.To.IsZero() {
		cond = append(cond, "at < "+a.Add("to", q.To)+"::timestamptz")
	}
	if len(q.Actions) > 0 {
		cond = append(cond, "action = ANY("+a.Add("actions", pq.Array(q.Actions))+"::text[])")
	}
	if q.Actor != "" {
		cond = append(cond, "lower(actor) = "+a.Add("actor", q.Actor))
	}
	return ` FROM (` + strings.Join(arms, "\n\tUNION ALL") + `) c(` + change.Columns + `) WHERE ` + strings.Join(cond, " AND ")
}

// wantsRuns reports whether q's entries include runs, which name nobody.
func (q *Query) wantsRuns() bool { return q.Actor == "" && q.wants(project.KindAutomation, change.Ran) }

// A run that never started, because the one before it was running or too many
// waited, is not a run.
const ranSQL = `r.status NOT IN ('skipped_overlap', 'skipped_backlog')`

// runDays is one row for each automation and day with runs, newest first and at
// most limit+1 an automation. It steps back a day at a time, so a page reads the
// runs of its own days and not a year of them. A day's row is placed at the
// day's end, where a run added to it later does not move it.
func (q *Query) runDays(a *change.Args, after place) (with, rows string) {
	zone := a.Add("zone", q.Zone.String()) + "::text"
	local := "date_trunc('day', d.t AT TIME ZONE " + zone + ")"
	start, end := fmt.Sprintf("(%s AT TIME ZONE %s)", local, zone), fmt.Sprintf("((%s + INTERVAL '1 day') AT TIME ZONE %s)", local, zone)
	bound := " AND " + ranSQL
	if !q.From.IsZero() {
		bound += " AND r.created_at >= " + a.Add("from", q.From) + "::timestamptz"
	}
	if !q.To.IsZero() {
		bound += " AND r.created_at < " + a.Add("to", q.To) + "::timestamptz"
	}
	first := bound
	if after.Key != "" {
		first += " AND r.created_at <= " + a.Add("after_at", after.time()) + "::timestamptz"
	}
	with = `, days AS (
		SELECT i.uid, i.project, i.item, 1 AS step, (SELECT max(r.created_at) FROM script_runs r WHERE r.script_id = i.uid` + first + `) AS t
		  FROM i WHERE i.kind = 'automation'
		UNION ALL
		SELECT d.uid, d.project, d.item, d.step + 1,
		       (SELECT max(r.created_at) FROM script_runs r WHERE r.script_id = d.uid AND r.created_at < ` + start + bound + `)
		  FROM days d WHERE d.t IS NOT NULL AND d.step <= ` + limit(a, q) + ` + 1)`
	return with, `
		SELECT 'rd' || d.uid || '/' || to_char(d.t AT TIME ZONE ` + zone + `, 'YYYY-MM-DD'), ` + end + ` - INTERVAL '1 microsecond', 'automation', 'ran', '',
		       FALSE, d.project, d.item, c.triggers, c.runs, c.failed, to_char(d.t AT TIME ZONE ` + zone + `, 'YYYY-MM-DD'), c.succeeded::text, '', '', ''
		  FROM days d CROSS JOIN LATERAL (
			SELECT count(*)::int AS runs, (count(*) FILTER (WHERE r.status = 'failed'))::int AS failed,
			       (count(*) FILTER (WHERE r.status = 'succeeded'))::int AS succeeded, string_agg(DISTINCT r.trigger_kind, ',') AS triggers
			  FROM script_runs r
			 WHERE r.script_id = d.uid AND r.created_at >= ` + start + ` AND r.created_at < ` + end + bound + `) c
		 WHERE d.t IS NOT NULL`
}

// entriesSQL is the statement reading a page's rows and one more, which says
// whether there is a next; "" for a query nothing answers.
func (q *Query) entriesSQL(v *view, after place) (stmt string, values []any) {
	a, with := statement(v)
	arms := []string{}
	if c := q.changes(a); c != "" {
		arms = append(arms, c)
	}
	if q.wantsRuns() {
		days, rows := q.runDays(a, after)
		with += days
		arms = append(arms, rows)
	}
	if len(arms) == 0 {
		return "", nil
	}
	cond := ""
	if after.Key != "" {
		cond = ` WHERE (at, key COLLATE "C") < (` + a.Add("after_at", after.time()) + `::timestamptz, ` + a.Add("after_key", after.Key) + `::text COLLATE "C")`
	}
	// The statement is this file's text; everything a caller sent is an argument.
	stmt = with + `, e(` + change.Columns + `) AS (` + strings.Join(arms, " UNION ALL ") + `)
		SELECT ` + change.Columns + ` FROM e` + cond + ` ORDER BY at DESC, key COLLATE "C" DESC LIMIT ` + limit(a, q) + ` + 1`
	return stmt, a.Values
}

// entries is a page's rows and, where there is a next page, one more.
func (s *Service) entries(ctx context.Context, v *view, q *Query, after place) ([]row, error) {
	stmt, values := q.entriesSQL(v, after)
	if stmt == "" {
		return []row{}, nil
	}
	return s.rows(ctx, stmt, values, (*row).columns)
}

// columns is where a row's columns are read to, in the order of change.Columns.
func (r *row) columns() []any {
	return []any{&r.key, &r.at, &r.kind, &r.action, &r.actor, &r.agent, &r.project, &r.item, &r.subject, &r.n, &r.m, &r.from, &r.to, &r.note, &r.ref, &r.outcome}
}

// lineColumns is a line's, in the order of change.Columns, line, what and versions.
func (r *row) lineColumns() []any { return append(r.columns(), &r.line, &r.what, &r.versions) }

func (s *Service) rows(ctx context.Context, stmt string, values []any, columns func(*row) []any) ([]row, error) {
	out := []row{}
	err := s.each(ctx, "timeline", stmt, values, func(scan discussed.Scan) error {
		var r row
		if err := scan(columns(&r)...); err != nil {
			return err
		}
		r.at = r.at.UTC()
		out = append(out, r)
		return nil
	})
	return out, err
}

// each runs one on every row stmt answers; what names them in an error.
func (s *Service) each(ctx context.Context, what, stmt string, values []any, one func(scan discussed.Scan) error) error {
	err := listquery.Interpreted(ctx, s.DB, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, stmt, values...)
		if err != nil {
			return fmt.Errorf("ask: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			if err := one(rows.Scan); err != nil {
				return fmt.Errorf("row: %w", err)
			}
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("rows: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("read %s: %w", what, err)
	}
	return nil
}

// place is a row's place in the order: its time, in the microseconds the
// database keeps, and its key.
type place struct {
	At  int64  `json:"t"`
	Key string `json:"k"`
}

// cursor names r's place, which the next page starts after.
func (r *row) cursor() string {
	b, _ := json.Marshal(place{At: r.at.UnixMicro(), Key: r.key}) // two plain fields always encode
	return base64.RawURLEncoding.EncodeToString(b)
}

// readCursor reads a next_cursor; the place of "" has no key, and is the start.
func readCursor(s string) (place, error) {
	var p place
	if s == "" {
		return p, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	if err != nil || p.Key == "" || p.At < 0 {
		return place{}, refused("cursor is not one this answers as next_cursor")
	}
	return p, nil
}

func (p place) time() time.Time { return time.UnixMicro(p.At).UTC() }

// Range reads from and to as a caller writes them: a time with its zone, or a
// date, which is the whole of that day in zone. "" leaves an end open.
func Range(from, to string, zone *time.Location) (start, end time.Time, err error) {
	if start, _, err = moment("from", from, zone); err != nil {
		return start, end, err
	}
	end, day, err := moment("to", to, zone)
	if day {
		end = end.AddDate(0, 0, 1)
	}
	return start, end, err
}

func moment(name, s string, zone *time.Location) (at time.Time, day bool, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false, nil
	}
	if at, err := time.Parse(time.RFC3339, s); err == nil {
		return at, false, nil
	}
	if at, err := time.ParseInLocation(time.DateOnly, s, zone); err == nil {
		return at, true, nil
	}
	return time.Time{}, false, refused("%s is a date (2026-12-19) or a time with its zone (2026-12-19T15:04:05Z)", name)
}

// Zone is the time zone a name gives, UTC for none.
func Zone(name string) (*time.Location, error) {
	if name == "" {
		return time.UTC, nil
	}
	at, err := time.LoadLocation(name)
	// "Local" is the server's zone, which nobody asked by name.
	if err != nil || name == "Local" {
		return nil, refused("tz is a time zone's name, such as Europe/Berlin")
	}
	return at, nil
}
