//go:build integration

package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// TestAuditStore_RealDB_ReadsAreNotCompiled holds every read of the store to
// running without JIT, whatever PostgreSQL estimates it to cost (#3722).
func TestAuditStore_RealDB_ReadsAreNotCompiled(t *testing.T) {
	db, compiled := testdb.Compiling(t)
	store := New(db, Config{RetentionDays: 90})
	ctx := t.Context()
	from, to := time.Now().Add(-48*time.Hour), time.Now()
	in := audit.MetricsFilter{StartTime: &from, EndTime: &to}

	for name, read := range map[string]func() error{
		"timeseries": func() error {
			_, err := store.Timeseries(ctx, audit.TimeseriesFilter{Resolution: audit.ResolutionDay, StartTime: &from, EndTime: &to})
			return err
		},
		"breakdown": func() error {
			_, err := store.Breakdown(ctx, audit.BreakdownFilter{GroupBy: audit.BreakdownByToolName})
			return err
		},
		"overview":    func() error { _, err := store.Overview(ctx, in); return err },
		"performance": func() error { _, err := store.Performance(ctx, in); return err },
		"enrichment":  func() error { _, err := store.Enrichment(ctx, in); return err },
		"discovery":   func() error { _, err := store.Discovery(ctx, in); return err },
		"query":       func() error { _, err := store.Query(ctx, audit.QueryFilter{Search: "orders"}); return err },
		"count":       func() error { _, err := store.Count(ctx, audit.QueryFilter{Search: "orders"}); return err },
		"count up to": func() error { _, err := store.CountUpTo(ctx, audit.QueryFilter{}, 10); return err },
		"distinct":    func() error { _, err := store.Distinct(ctx, colUserID, &from, &to); return err },
		"pairs":       func() error { _, err := store.DistinctPairs(ctx, colUserID, colUserEmail, &from, &to); return err },
		"prompts":     func() error { _, err := store.PromptUsage(ctx, []string{"p"}); return err },
		"resources":   func() error { _, err := store.ResourceUsage(ctx, []string{"r"}); return err },
	} {
		require.NoError(t, read(), name)
	}
	assert.Empty(t, compiled.Reading("audit_logs"))
}
