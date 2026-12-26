//go:build integration

package enrichment_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sources"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

func rule(tool, sql string) enrichment.Rule {
	return enrichment.Rule{
		ConnectionName: "crm", ToolName: tool, Name: "Rule of " + tool, Enabled: true, CreatedBy: "dana@example.com",
		EnrichAction: enrichment.Action{Source: "trino", Operation: "query", Parameters: map[string]any{"connection": "w", "sql_template": sql}},
	}
}

func TestRulesKeepTheirOrderAndVersion_RealDB(t *testing.T) {
	ctx := context.Background()
	store := enrichment.NewPostgresStore(testdb.New(t))
	first, err := store.Create(ctx, rule("crm__get", "SELECT 1"))
	require.NoError(t, err)
	_, err = store.Create(ctx, rule("crm__get", "SELECT 2"))
	require.NoError(t, err)

	first.UpdatedBy = "sam@example.com"
	saved, err := store.Update(basedon.With(ctx, first.Version()), first)
	require.NoError(t, err)
	rules, err := store.List(ctx, "crm", "crm__get", true)
	require.NoError(t, err)
	require.Len(t, rules, 2)
	assert.Equal(t, first.ID, rules[0].ID, "saving a rule does not move it")
	assert.Equal(t, saved.Version(), rules[0].Version())

	_, err = store.Update(basedon.With(ctx, first.Version()), first)
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, "sam@example.com", stale.By)
	require.ErrorAs(t, store.Delete(basedon.With(ctx, "1"), first.ID), &stale)
	require.NoError(t, store.Delete(basedon.With(ctx, saved.Version()), first.ID))
	require.ErrorIs(t, store.Delete(basedon.With(ctx, "1"), first.ID), enrichment.ErrRuleNotFound)
}

// The upgrade turns off a stored rule that does more than read, and says why.
func TestRefusedRulesAreTurnedOff_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	store := enrichment.NewPostgresStore(db)
	reads, err := store.Create(ctx, rule("crm__get", "SELECT 1"))
	require.NoError(t, err)
	changes, err := store.Create(ctx, rule("crm__list", "DELETE FROM t"))
	require.NoError(t, err)
	reg := enrichment.NewSourceRegistry()
	reg.Register(sources.NewTrinoSource(nil))

	require.NoError(t, enrichment.TurnOffRefused(ctx, store, reg))
	require.NoError(t, enrichment.TurnOffRefused(ctx, store, reg), "a second replica finds nothing to do")

	kept, err := store.Get(ctx, reads.ID)
	require.NoError(t, err)
	assert.True(t, kept.Enabled)
	assert.Empty(t, kept.OffReason)
	off, err := store.Get(ctx, changes.ID)
	require.NoError(t, err)
	assert.False(t, off.Enabled)
	assert.Contains(t, off.OffReason, "only a single read-only statement")
	assert.Equal(t, "Rule of crm__list", off.Name)
}
