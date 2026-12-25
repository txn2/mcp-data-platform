package callnumbers

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/toolkind"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

const (
	failed = audit.SQLFailed
	held   = audit.SQLRanNothing
	// most is how many values of one dimension are answered; the rest is one
	// number.
	most = 200
)

var psql = sq.StatementBuilder.PlaceholderFormat(sq.Dollar)

// Figures are the numbers of a time.
type Figures struct {
	Calls  int `json:"calls" example:"1184"`
	Failed int `json:"failed" example:"58"`
	// Held are the calls that waited for an approval or an answer. They are
	// neither failed nor finished.
	Held int `json:"held" example:"4"`
	// SuccessRate is from 0 to 1 over the finished calls, missing when none
	// finished. The times are missing then too.
	SuccessRate *float64 `json:"success_rate,omitempty" example:"0.951"`
	AverageMS   *float64 `json:"average_ms,omitempty" example:"1840"`
	MedianMS    *float64 `json:"median_ms,omitempty" example:"820"`
	P95MS       *float64 `json:"p95_ms,omitempty" example:"4100"`
	People      int      `json:"people" example:"41"`
	Tools       int      `json:"tools" example:"34"`
	// Enriched is the part of the finished calls, from 0 to 1, whose answer
	// had descriptions and rules of the catalog added.
	Enriched *float64 `json:"enriched,omitempty" example:"0.63"`
}

// Step is one step of the time.
type Step struct {
	At       time.Time `json:"at"`
	Worked   int       `json:"worked" example:"48"`
	Held     int       `json:"held" example:"0"`
	Failed   int       `json:"failed" example:"2"`
	MedianMS *float64  `json:"median_ms,omitempty" example:"810"`
	P95MS    *float64  `json:"p95_ms,omitempty" example:"3900"`
}

// Part is one value of what the calls are counted by.
type Part struct {
	// Value goes into the filter of Events with the same name.
	Value  string `json:"value" example:"trino_query"`
	Name   string `json:"name" example:"Run a query"`
	Calls  int    `json:"calls" example:"412"`
	Failed int    `json:"failed" example:"12"`
}

// Parts is the calls counted by one thing, the most frequent first.
type Parts struct {
	Items []Part `json:"items"`
	// Others is how many further values there are, and OthersCalls and
	// OthersFailed what they come to.
	Others       int `json:"others" example:"0"`
	OthersCalls  int `json:"others_calls" example:"0"`
	OthersFailed int `json:"others_failed" example:"0"`
}

// Numbers is everything about the calls of a time.
type Numbers struct {
	period.Period
	Now Figures `json:"now"`
	// Before is the same length of time before, missing when the log does not
	// go back that far.
	Before *Figures `json:"before,omitempty"`
	Steps  []Step   `json:"steps"`
	// By counts the calls by reason, tool, person, persona, source, kind and
	// connection. By reason only failed calls are counted.
	By map[string]Parts `json:"by"`
	// KeptDays is how long the log keeps a call, 0 for always.
	KeptDays int `json:"kept_days" example:"90"`
}

// The things calls are counted by.
const (
	ByReason     = "reason"
	ByTool       = "tool"
	ByPerson     = "person"
	ByPersona    = "persona"
	BySource     = "source"
	ByKind       = "kind"
	ByConnection = "connection"
)

// Log reads the audit log.
type Log struct {
	DB       *sql.DB
	KeptDays int
	// Titles are what a person reads for the tools.
	Titles func(context.Context) toollist.Titles
}

// Of says which calls are counted.
type Of struct {
	// Kinds are the kinds of event that are calls.
	Kinds []audit.EventType
	Tool  string
}

func (o Of) where() sq.Sqlizer {
	kinds := make([]string, len(o.Kinds))
	for i, k := range o.Kinds {
		kinds[i] = string(k)
	}
	and := sq.And{sq.Eq{"event_kind": kinds}}
	if o.Tool != "" {
		and = append(and, sq.Eq{"tool_name": o.Tool})
	}
	return and
}

// Numbers reads the numbers of a time, its statements beside each other.
func (l *Log) Numbers(ctx context.Context, p period.Period, of Of) (Numbers, error) {
	out := Numbers{Period: p, KeptDays: l.KeptDays}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		out.Now, out.Before, err = l.figures(ctx, p, of)
		return err
	})
	g.Go(func() (err error) {
		out.Steps, err = l.steps(ctx, p, of)
		return err
	})
	g.Go(func() (err error) {
		out.By, err = l.parts(ctx, p, of)
		return err
	})
	if err := g.Wait(); err != nil {
		return out, fmt.Errorf("counting the calls: %w", err)
	}
	return out, nil
}

const (
	tookSQL    = "duration_ms) FILTER (WHERE NOT " + held + ")"
	averageSQL = "AVG(" + tookSQL
	medianSQL  = "PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY " + tookSQL
	p95SQL     = "PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY " + tookSQL
	callsSQL   = "COUNT(*)"
	failedSQL  = "COUNT(*) FILTER (WHERE " + failed + ")"
	heldSQL    = "COUNT(*) FILTER (WHERE " + held + ")"
	atColumn   = "timestamp"
)

func (l *Log) figures(ctx context.Context, p period.Period, of Of) (now Figures, before *Figures, err error) {
	kept := p.Kept(l.KeptDays, time.Now())
	when := sq.Or{sq.And{sq.GtOrEq{atColumn: p.From}, sq.Lt{atColumn: p.To}}}
	if kept {
		when = append(when, sq.And{sq.GtOrEq{atColumn: p.BeforeFrom}, sq.Lt{atColumn: p.BeforeTo}})
		before = &Figures{}
	}
	rows, err := psql.Select().Column("timestamp >= ? AS now", p.From).Columns(
		callsSQL, failedSQL, heldSQL, averageSQL, medianSQL, p95SQL,
		"COUNT(DISTINCT "+PersonSQL+")", "COUNT(DISTINCT tool_name)",
		"COUNT(*) FILTER (WHERE enrichment_applied AND NOT "+held+")",
	).From("audit_logs").Where(when).Where(of.where()).GroupBy("now").RunWith(l.DB).QueryContext(ctx)
	if err != nil {
		return now, nil, fmt.Errorf("reading the numbers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var f Figures
		var isNow bool
		var enriched int
		if err := rows.Scan(&isNow, &f.Calls, &f.Failed, &f.Held, &f.AverageMS, &f.MedianMS, &f.P95MS, &f.People, &f.Tools, &enriched); err != nil {
			return now, nil, fmt.Errorf("reading the numbers: %w", err)
		}
		if done := f.Calls - f.Held; done > 0 {
			f.SuccessRate = new(1 - float64(f.Failed)/float64(done))
			f.Enriched = new(float64(enriched) / float64(done))
		}
		if isNow {
			now = f
		} else {
			before = &f
		}
	}
	if err := rows.Err(); err != nil {
		return now, nil, fmt.Errorf("reading the numbers: %w", err)
	}
	return now, before, nil
}

func (l *Log) steps(ctx context.Context, p period.Period, of Of) ([]Step, error) {
	out := make([]Step, len(p.Starts))
	for i, at := range p.Starts {
		out[i].At = at
	}
	rows, err := psql.Select().Column("width_bucket(timestamp, ?::timestamptz[]) AS step", pq.Array(p.Starts)).
		Columns(callsSQL, failedSQL, heldSQL, medianSQL, p95SQL).From("audit_logs").
		Where(sq.GtOrEq{atColumn: p.From}).Where(sq.Lt{atColumn: p.To}).Where(of.where()).
		GroupBy("step").RunWith(l.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the steps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var i, calls int
		var s Step
		if err := rows.Scan(&i, &calls, &s.Failed, &s.Held, &s.MedianMS, &s.P95MS); err != nil {
			return nil, fmt.Errorf("reading the steps: %w", err)
		}
		if i < 1 || i > len(out) {
			continue
		}
		s.At, s.Worked = out[i-1].At, calls-s.Failed-s.Held
		out[i-1] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the steps: %w", err)
	}
	return out, nil
}

var things = []struct{ name, sql string }{
	{ByReason, ""},
	{ByTool, "COALESCE(tool_name, '')"},
	{ByPerson, PersonSQL},
	{ByPersona, PersonaSQL},
	{BySource, SourceSQL},
	{ByKind, toolkind.SQL},
	{ByConnection, "COALESCE(connection, '')"},
}

// parts counts the calls by each thing in one read of the log.
func (l *Log) parts(ctx context.Context, p period.Period, of Of) (map[string]Parts, error) {
	inner := psql.Select().From("audit_logs").Where(sq.GtOrEq{atColumn: p.From}).Where(sq.Lt{atColumn: p.To}).Where(of.where()).
		Column(failed + " AS bad")
	out := make(map[string]Parts, len(things))
	sets, which, value := make([]string, len(things)), make([]string, len(things)), make([]string, len(things))
	for i, t := range things {
		expr := t.sql
		if t.name == ByReason {
			expr = ReasonSQL()
		}
		inner = inner.Column("(" + expr + ") AS by_" + t.name)
		sets[i] = "(by_" + t.name + ")"
		which[i] = "WHEN GROUPING(by_" + t.name + ") = 0 THEN '" + t.name + "'"
		value[i] = "WHEN GROUPING(by_" + t.name + ") = 0 THEN by_" + t.name
		out[t.name] = Parts{Items: []Part{}}
	}
	rows, err := psql.Select("CASE "+strings.Join(which, " ")+" END AS thing", "CASE "+strings.Join(value, " ")+" END AS value",
		"COUNT(*) AS calls", "COUNT(*) FILTER (WHERE bad)").FromSelect(inner, "c").
		GroupBy("GROUPING SETS ("+strings.Join(sets, ", ")+")").OrderBy("calls DESC", "value").RunWith(l.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the parts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	name := l.names(ctx)
	for rows.Next() {
		var thing string
		var v sql.NullString
		var one Part
		if err := rows.Scan(&thing, &v, &one.Calls, &one.Failed); err != nil {
			return nil, fmt.Errorf("reading the parts: %w", err)
		}
		if thing == ByReason && !v.Valid { // the calls that did not fail
			continue
		}
		one.Value, one.Name = v.String, name(thing, v.String)
		out[thing] = out[thing].with(one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the parts: %w", err)
	}
	return out, nil
}

func (p Parts) with(one Part) Parts {
	if len(p.Items) < most {
		p.Items = append(p.Items, one)
		return p
	}
	p.Others++
	p.OthersCalls += one.Calls
	p.OthersFailed += one.Failed
	return p
}

func (l *Log) names(ctx context.Context) func(thing, value string) string {
	titles := l.Titles(ctx)
	return func(thing, value string) string {
		switch {
		case thing == ByReason:
			return ReasonName(value)
		case thing == BySource:
			return SourceName(value)
		case thing == ByTool:
			return titles.Of(value)
		case thing == ByKind:
			return toolkind.Name(value)
		case thing == ByPersona && value == "":
			return "No persona"
		case value == "":
			return "None"
		default:
			return value
		}
	}
}

// PerTool is the calls of every tool in a time, by the tool's name.
func (l *Log) PerTool(ctx context.Context, from time.Time) (map[string]Figures, error) {
	rows, err := psql.Select("tool_name", callsSQL, failedSQL, heldSQL).From("audit_logs").
		Where(sq.GtOrEq{atColumn: from}).Where(Of{Kinds: ToolCalls}.where()).GroupBy("tool_name").RunWith(l.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("counting the calls of the tools: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Figures{}
	for rows.Next() {
		var tool string
		var f Figures
		if err := rows.Scan(&tool, &f.Calls, &f.Failed, &f.Held); err != nil {
			return nil, fmt.Errorf("counting the calls of the tools: %w", err)
		}
		out[tool] = f
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting the calls of the tools: %w", err)
	}
	return out, nil
}

// ToolCalls are the kinds of event that are a call of a tool. The calls of the
// API tools are recorded under a kind of their own.
var ToolCalls = []audit.EventType{audit.EventTypeMCPToolCall, audit.EventTypeAPIGatewayInvoke}
