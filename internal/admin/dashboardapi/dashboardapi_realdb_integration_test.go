//go:build integration

package dashboardapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	auditpg "github.com/txn2/mcp-data-platform/pkg/audit/postgres"
)

func TestDashboard_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	store := auditpg.New(db, auditpg.Config{RetentionDays: 90})
	for i := range 12 {
		require.NoError(t, store.Log(ctx, audit.Event{
			ID: audit.NewEventID(), Timestamp: time.Now().Add(-time.Duration(i) * time.Minute), UserID: "ann", ToolName: "trino_query",
			ErrorCategory: "upstream_5xx", EventKind: audit.EventTypeMCPToolCall, Source: "mcp",
		}))
	}
	_, err := db.ExecContext(ctx, `INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status) VALUES ('resources', 'r1', 'write', 'failed')`)
	require.NoError(t, err)
	traffic := &sitetraffic.Store{DB: db}
	_, err = db.ExecContext(ctx, `INSERT INTO site_traffic_replicas (grain, bucket, instance, running, c2xx, l3) VALUES
		('hour', DATE_TRUNC('hour', NOW()), 'platform-a:8080', TRUE, 5, 5), ('hour', DATE_TRUNC('hour', NOW()), 'gone:8080', FALSE, 2, 2),
		('minute', DATE_TRUNC('minute', NOW()), 'platform-a:8080', FALSE, 1, 1)`)
	require.NoError(t, err)

	c := config(metrics(t), http.DefaultClient)
	c.DB, c.Traffic, c.Counting = db, traffic, func() bool { return true }
	c.Calls = &callnumbers.Log{DB: db, KeptDays: 90, Titles: func(context.Context) toollist.Titles { return toollist.Titles{"trino_query": "Run a query"} }}

	var seen Checked
	ask(t, c, "attention", &seen)
	require.NotEmpty(t, seen.Items)
	assert.Equal(t, toolFailing, seen.Items[0].Kind)
	assert.Equal(t, "Run a query", seen.Items[0].Tool.Title)
	last := seen.Items[len(seen.Items)-1]
	assert.Equal(t, Attention{Kind: notIndexed, Tab: "indexing", Count: 1}, last)
	assert.Empty(t, seen.NotChecked)

	var calls Activity
	ask(t, c, "mcp?at=24h", &calls)
	assert.Equal(t, 12, calls.Now.Failed)
	assert.True(t, calls.Recording)
	var hours Rhythm
	ask(t, c, "rhythm", &hours)
	assert.Equal(t, "on", hours.Metrics)

	var h Health
	ask(t, c, "health?at=7d", &h)
	require.Len(t, h.Sites.Copies, 1)
	assert.Equal(t, "platform-a", h.Sites.Copies[0].Name)
	assert.Equal(t, int64(5), h.Sites.Copies[0].Requests)
	assert.Equal(t, int64(2), h.Sites.Earlier.Requests)
	ask(t, c, "health?at=1h", &h)
	assert.Equal(t, int64(1), h.Sites.Copies[0].Requests, "an hour is counted by the minute")

	require.NoError(t, db.Close())
	for _, path := range []string{"attention?fresh=true", "mcp", "rhythm", "health"} {
		code, _ := ask(t, c, path, nil)
		assert.Equal(t, http.StatusInternalServerError, code, path)
	}
}
