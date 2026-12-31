//go:build integration

package callnumbers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/toolkind"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	auditpg "github.com/txn2/mcp-data-platform/pkg/audit/postgres"
)

func event(at time.Time, user, tool, source, category string, ms int64) audit.Event {
	e := audit.Event{
		ID: audit.NewEventID(), Timestamp: at, UserID: user, UserEmail: user + "@example.com", Persona: "analyst", ToolName: tool,
		ToolkitKind: "trino", Connection: "warehouse", Source: source, DurationMS: ms, Success: category == "", ErrorCategory: category,
		EventKind: audit.EventTypeMCPToolCall,
	}
	if tool == "api_invoke_endpoint" {
		e.ToolkitKind, e.EventKind = "api", audit.EventTypeAPIGatewayInvoke
	}
	return e
}

func TestNumbers_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	now := time.Now().UTC()
	store := auditpg.New(db, auditpg.Config{RetentionDays: 90})
	for _, e := range []audit.Event{
		event(now.Add(-time.Minute), "ann", "trino_query", "mcp", "", 100),
		event(now.Add(-2*time.Minute), "ann", "trino_query", "mcp", "schema_required", 300),
		event(now.Add(-3*time.Minute), "ben", "search", "admin", "a_new_one", 200),
		event(now.Add(-4*time.Minute), "ben", "trino_execute", "script", "input_required", 90000),
		event(now.Add(-61*time.Minute), "cid", "search", "portal", "", 50),
		event(now.Add(-time.Minute), "ann", "api_invoke_endpoint", "rest", "upstream_4xx", 10),
	} {
		require.NoError(t, store.Log(ctx, e))
	}
	log := &Log{DB: db, KeptDays: 90, Titles: func(context.Context) toollist.Titles {
		return toollist.Titles{"trino_query": "Run a query"}
	}}
	p, err := period.Of("1h", time.UTC, now)
	require.NoError(t, err)
	got, err := log.Numbers(ctx, p, Of{Kinds: []audit.EventType{audit.EventTypeMCPToolCall}})
	require.NoError(t, err)
	assert.Equal(t, 4, got.Now.Calls)
	assert.Equal(t, 2, got.Now.Failed)
	assert.Equal(t, 1, got.Now.Held)
	assert.InDelta(t, 1.0/3, *got.Now.SuccessRate, 0.001)
	assert.InDelta(t, 200, *got.Now.AverageMS, 0.1, "a call that waited is not timed")
	assert.InDelta(t, 200, *got.Now.MedianMS, 0.1)
	assert.Equal(t, 2, got.Now.People)
	require.NotNil(t, got.Before)
	assert.Equal(t, 1, got.Before.Calls)

	require.Len(t, got.Steps, 12)
	sum := Step{}
	for _, s := range got.Steps {
		sum.Worked += s.Worked
		sum.Failed += s.Failed
		sum.Held += s.Held
	}
	assert.Equal(t, Step{Worked: 1, Failed: 2, Held: 1}, sum)

	assert.Equal(t, []Part{{"columns", "Asked for data before reading the table’s columns", 1, 1}, {"other", "Another reason", 1, 1}}, got.By[ByReason].Items)
	assert.Equal(t, Part{"trino_query", "Run a query", 2, 1}, got.By[ByTool].Items[0])
	assert.Equal(t, []Part{{"mcp", "Assistants", 2, 1}, {"portal", "The portal", 1, 1}, {"script", "Scripts", 1, 0}}, got.By[BySource].Items)
	assert.Len(t, got.By[ByPerson].Items, 2)

	one, err := log.Numbers(ctx, p, Of{Kinds: ToolCalls, Tool: "api_invoke_endpoint"})
	require.NoError(t, err)
	assert.Equal(t, 1, one.Now.Calls, "a call of an API tool is a call")

	whole, err := log.Numbers(ctx, p, Of{Kinds: ToolCalls})
	require.NoError(t, err)
	calls := 0
	for _, kind := range whole.By[ByKind].Items {
		calls += kind.Calls
		assert.Equal(t, toolkind.Name(kind.Value), kind.Name)
	}
	assert.Equal(t, whole.Now.Calls, calls, "every call is of one kind of tool")
	assert.Greater(t, len(whole.By[ByKind].Items), 1)

	log.KeptDays = 1
	week, err := period.Of("7d", time.UTC, now)
	require.NoError(t, err)
	got, err = log.Numbers(ctx, week, Of{Kinds: ToolCalls})
	require.NoError(t, err)
	assert.Nil(t, got.Before, "the log does not go back that far")

	per, err := log.PerTool(ctx, now.Add(-24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, Figures{Calls: 2, Failed: 1}, per["trino_query"])
	assert.Equal(t, Figures{Calls: 1, Held: 1}, per["trino_execute"])
}

func TestNumbersOfNothing_RealDB(t *testing.T) {
	db, compiled := testdb.Compiling(t)
	log := &Log{DB: db, Titles: func(context.Context) toollist.Titles { return nil }}
	p, err := period.Of("24h", nil, time.Now())
	require.NoError(t, err)
	got, err := log.Numbers(context.Background(), p, Of{Kinds: ToolCalls})
	require.NoError(t, err)
	assert.Nil(t, got.Now.SuccessRate, "nothing finished is no rate")
	assert.Zero(t, *got.Before)
	assert.Empty(t, got.By[ByTool].Items)
	assert.Equal(t, "mcp-new", SourceName("mcp-new"))
	assert.Equal(t, "refused", ReasonOf("upstream_4xx"))
	assert.Equal(t, other, ReasonOf("no such"))

	events, err := log.OtherEvents(context.Background(), p)
	require.NoError(t, err)
	assert.Empty(t, events)
	failing, err := log.Failing(context.Background(), time.Now())
	require.NoError(t, err)
	assert.Empty(t, failing)
	assert.Empty(t, compiled.Reading("audit_logs"), "no count of the log is compiled (#3722)")
}

func TestFailing_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	now := time.Now().UTC()
	store := auditpg.New(db, auditpg.Config{RetentionDays: 90})
	add := func(n int, at time.Time, tool, category string) {
		for range n {
			require.NoError(t, store.Log(ctx, event(at, "ann", tool, "mcp", category, 10)))
		}
	}
	add(12, now.Add(-10*time.Minute), "trino_query", "upstream_5xx")
	add(3, now.Add(-10*time.Minute), "trino_query", "")
	add(20, now.Add(-48*time.Hour), "trino_query", "upstream_5xx")
	add(9, now.Add(-10*time.Minute), "search", "upstream_5xx")
	add(12, now.Add(-10*time.Minute), "s3_object", "upstream_5xx")
	add(600, now.Add(-48*time.Hour), "s3_object", "upstream_5xx")
	add(30, now.Add(-10*time.Minute), "trino_execute", "input_required")
	admin := event(now.Add(-time.Minute), "ann", "update_setting", "admin", "", 1)
	admin.EventKind = audit.EventTypeAdmin
	require.NoError(t, store.Log(ctx, admin))

	log := &Log{DB: db, Titles: func(context.Context) toollist.Titles { return toollist.Titles{"trino_query": "Run a query"} }}
	got, err := log.Failing(ctx, now)
	require.NoError(t, err)
	require.Len(t, got, 1, "one with few failures, one that always fails and one that waits are left out")
	assert.Equal(t, "Run a query", got[0].Title)
	assert.Equal(t, 15, got[0].Calls)
	assert.Equal(t, 12, got[0].Failed)
	assert.InDelta(t, 20.0/168, got[0].Usual, 0.001)

	p, err := period.Of("1h", time.UTC, now)
	require.NoError(t, err)
	other, err := log.OtherEvents(ctx, p)
	require.NoError(t, err)
	assert.Equal(t, []Part{{Value: "admin", Name: "Changes by administrators", Calls: 1}}, other)
	hours, err := log.PerStep(ctx, period.Week(time.UTC, now))
	require.NoError(t, err)
	require.Len(t, hours, 168)
	var sum int64
	for _, n := range hours {
		sum += n
	}
	assert.Equal(t, int64(686), sum)
	assert.Equal(t, "something_new", EventName("something_new"))
}
