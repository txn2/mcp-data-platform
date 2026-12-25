//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/audit/postgres"
)

func TestCallsAreFoundByKeyAndBySecret_RealDB(t *testing.T) {
	store := postgres.New(testdb.New(t), postgres.Config{RetentionDays: 30})
	ctx := context.Background()
	for _, ev := range []audit.Event{
		{ID: "with-key", KeyName: "nightly"},
		{ID: "named", Secrets: []string{"crm-token", "other"}},
		{ID: "by-connection", Connection: "crm"},
		{ID: "neither", Connection: "warehouse"},
	} {
		ev.Timestamp, ev.ToolName, ev.UserID = time.Now().UTC(), "x", "u"
		require.NoError(t, store.Log(ctx, ev))
	}
	ids := func(f audit.QueryFilter) []string {
		t.Helper()
		got, err := store.Query(ctx, f)
		require.NoError(t, err)
		n, err := store.Count(ctx, f)
		require.NoError(t, err)
		assert.Equal(t, len(got), n)
		out := []string{}
		for _, ev := range got {
			out = append(out, ev.ID)
		}
		return out
	}
	assert.Equal(t, []string{"with-key"}, ids(audit.QueryFilter{APIKey: "nightly"}))
	assert.Equal(t, []string{"named"}, ids(audit.QueryFilter{Secret: "crm-token"}))
	assert.ElementsMatch(t, []string{"named", "by-connection"}, ids(audit.QueryFilter{Secret: "crm-token", SecretConnections: []string{"crm"}}))
}
