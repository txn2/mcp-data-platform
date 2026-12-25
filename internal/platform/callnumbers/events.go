package callnumbers

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// eventNames is what a person reads for the events that are not calls.
var eventNames = map[audit.EventType]string{
	audit.EventTypeEndpointRequest: "Requests to endpoints",
	audit.EventTypeScriptRun:       "Script runs",
	audit.EventTypeResourceRead:    "Resources read",
	audit.EventTypeAdmin:           "Changes by administrators",
	audit.EventTypePromptServe:     "Prompts used",
	audit.EventTypeResourceMove:    "Resources moved",
	audit.EventTypeResourceDelete:  "Resources deleted",
	audit.EventTypeFormDecrypt:     "Protected form answers read",
}

// EventName is what a person reads for a kind of event that is not a call.
func EventName(kind string) string {
	if name := eventNames[audit.EventType(kind)]; name != "" {
		return name
	}
	return kind
}

// OtherEvents counts what the log holds of a time besides calls, by the kind of
// event, the most frequent first.
func (l *Log) OtherEvents(ctx context.Context, p period.Period) ([]Part, error) {
	calls := make([]string, len(ToolCalls))
	for i, k := range ToolCalls {
		calls[i] = string(k)
	}
	rows, err := psql.Select("event_kind", callsSQL+" AS n", failedSQL).From("audit_logs").
		Where(sq.GtOrEq{atColumn: p.From}).Where(sq.Lt{atColumn: p.To}).Where(sq.NotEq{"event_kind": calls}).
		GroupBy("event_kind").OrderBy("n DESC", "event_kind").RunWith(l.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("counting the other events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Part{}
	for rows.Next() {
		var one Part
		if err := rows.Scan(&one.Value, &one.Calls, &one.Failed); err != nil {
			return nil, fmt.Errorf("counting the other events: %w", err)
		}
		one.Name = EventName(one.Value)
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting the other events: %w", err)
	}
	return out, nil
}

// PerStep is how many calls began in each step of a time.
func (l *Log) PerStep(ctx context.Context, p period.Period) ([]int64, error) {
	steps, err := l.steps(ctx, p, Of{Kinds: ToolCalls})
	if err != nil {
		return nil, err
	}
	out := make([]int64, len(steps))
	for i, s := range steps {
		out[i] = int64(s.Worked + s.Failed + s.Held)
	}
	return out, nil
}

// When a tool fails far more often than usual: in the last hour at least
// minFailed calls of it did, and timesUsual as many as in an hour of the seven
// days before.
const (
	minFailed  = 10
	timesUsual = 5
	usualHours = 7 * 24
)

// Failing is a tool that fails far more often than usual.
type Failing struct {
	Tool  string `json:"tool" example:"trino_query"`
	Title string `json:"title" example:"Run a query"`
	// Calls and Failed are those of the last hour.
	Calls  int `json:"calls" example:"900"`
	Failed int `json:"failed" example:"412"`
	// Usual is how many calls of it failed in an hour of the seven days before.
	Usual float64 `json:"usual" example:"3.2"`
}

// Failing finds the tools that fail far more often than usual.
func (l *Log) Failing(ctx context.Context, now time.Time) ([]Failing, error) {
	last, err := l.PerTool(ctx, now.Add(-time.Hour))
	if err != nil {
		return nil, err
	}
	out, names := []Failing{}, []string{}
	for tool, f := range last {
		if f.Failed >= minFailed {
			out, names = append(out, Failing{Tool: tool, Calls: f.Calls, Failed: f.Failed}), append(names, tool)
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	usual, err := l.failedBefore(ctx, names, now)
	if err != nil {
		return nil, err
	}
	titles := l.Titles(ctx)
	for i := range out {
		out[i].Usual, out[i].Title = float64(usual[out[i].Tool])/usualHours, titles.Of(out[i].Tool)
	}
	out = slices.DeleteFunc(out, func(f Failing) bool { return float64(f.Failed) < timesUsual*f.Usual })
	slices.SortFunc(out, func(a, b Failing) int { return cmp.Or(b.Failed-a.Failed, cmp.Compare(a.Tool, b.Tool)) })
	return out, nil
}

func (l *Log) failedBefore(ctx context.Context, tools []string, now time.Time) (map[string]int, error) {
	end := now.Add(-time.Hour)
	rows, err := psql.Select("tool_name", "COUNT(*)").From("audit_logs").
		Where(sq.GtOrEq{atColumn: end.Add(-usualHours * time.Hour)}).Where(sq.Lt{atColumn: end}).Where(sq.Eq{"tool_name": tools}).
		Where(Of{Kinds: ToolCalls}.where()).Where(audit.SQLFailed).GroupBy("tool_name").RunWith(l.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("counting the failures of the days before: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var tool string
		var n int
		if err := rows.Scan(&tool, &n); err != nil {
			return nil, fmt.Errorf("counting the failures of the days before: %w", err)
		}
		out[tool] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting the failures of the days before: %w", err)
	}
	return out, nil
}
