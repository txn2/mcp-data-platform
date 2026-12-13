package catalogcopies

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/catalogfake"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

const (
	path      = "sales.public.orders"
	warehouse = "mcp:dataset:(trino,warehouse,sales.public.orders)"
	analytics = "mcp:dataset:(trino,analytics,sales.public.orders)"
)

// connections are three names for two engines.
func connections(t *testing.T) lister {
	t.Helper()
	multi, err := trinokit.NewMulti(trinokit.MultiConfig{
		DefaultConnection: "warehouse",
		Instances: map[string]trinokit.Config{
			"warehouse": {Host: "trino.internal", Port: 8080, User: "u"},
			"analytics": {Host: "trino.internal", Port: 8080, User: "v"},
			"lakehouse": {Host: "trino2.internal", Port: 8080, User: "u"},
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = multi.Close() })
	return func() []registry.Toolkit { return []registry.Toolkit{multi} }
}

func describe(t *testing.T, s *catalogfake.Store, ref catalog.Ref, text string, tags ...string) {
	t.Helper()
	v, err := json.Marshal(text)
	require.NoError(t, err)
	_, err = s.WriteAspect(context.Background(), ref, catalog.AspectDescription, v, "ana@example.com")
	require.NoError(t, err)
	if len(tags) > 0 {
		v, err = json.Marshal(tags)
		require.NoError(t, err)
		_, err = s.WriteAspect(context.Background(), ref, catalog.AspectTags, v, "ana@example.com")
		require.NoError(t, err)
	}
}

func everywhere(string) bool { return true }

func not(reference string) func(string) bool {
	return func(r string) bool { return r != reference }
}

// retiredOnAnalytics is the table retired on analytics, and live on the
// connections named.
func retiredOnAnalytics(t *testing.T, live ...string) (*catalogfake.Store, catalog.Ref) {
	t.Helper()
	s := catalogfake.New()
	old := s.AddDataset("analytics", path, "id", "email")
	describe(t, s, old, "The old text.", "PII", "finance")
	describe(t, s, catalog.ColumnRef(old, "email"), "The old column text.", "pii", "contact")
	for _, c := range live {
		describe(t, s, s.AddDataset(c, path, "id", "email", "currency"), "The text on "+c+".")
	}
	require.NoError(t, s.MarkDatasetRemoved(context.Background(), old))
	return s, old
}

func TestCurrentFollowsARetiredEntryToTheLiveOne(t *testing.T) {
	s, old := retiredOnAnalytics(t, "warehouse", "lakehouse")
	d, retired, err := New(s, connections(t)).Current(context.Background(), old, everywhere)
	require.NoError(t, err)
	assert.Equal(t, warehouse, d.Reference)
	assert.Equal(t, "The text on warehouse.", d.Aspects.Description)
	assert.Len(t, d.Columns, 3)
	require.NotNil(t, retired)
	assert.Equal(t, analytics, retired.Reference)
	assert.Equal(t, warehouse, retired.LiveReference)
	assert.False(t, retired.Withheld)
	assert.Contains(t, retired.Note, warehouse)
	assert.Contains(t, retired.Note, "retired on "+retired.RetiredAt.UTC().Format("2006-01-02"))
}

func TestCurrentWithholdsWhenTheLiveEntryIsOutOfReach(t *testing.T) {
	s, old := retiredOnAnalytics(t, "warehouse")
	d, retired, err := New(s, connections(t)).Current(context.Background(), old, not(warehouse))
	require.NoError(t, err)
	assert.Equal(t, analytics, d.Reference)
	require.NotNil(t, retired)
	assert.True(t, retired.Withheld)
	assert.NotNil(t, d.RemovedAt)
	both, err := json.Marshal([]any{d, retired})
	require.NoError(t, err)
	assert.NotContains(t, string(both), "warehouse", "the live entry's connection is not named")
	assert.NotContains(t, string(both), "text", "neither entry's curation is served")
	assert.Equal(t, []string{"PII"}, d.Aspects.Tags, "what marks sensitive data stays")
	require.Len(t, d.Columns, 2)
	assert.Equal(t, []string{"pii"}, d.Columns[1].Aspects.Tags)
}

func TestCurrentReturnsTheOnlyEntryThereIs(t *testing.T) {
	// Live on another engine only: that is another table.
	s, old := retiredOnAnalytics(t, "lakehouse")
	d, retired, err := New(s, connections(t)).Current(context.Background(), old, everywhere)
	require.NoError(t, err)
	assert.Equal(t, "The old text.", d.Aspects.Description)
	require.NotNil(t, retired)
	assert.Empty(t, retired.LiveReference)
	assert.False(t, retired.Withheld)
	assert.Contains(t, retired.Note, "its connection no longer sees the table")
}

func TestCurrentLeavesALiveEntryAlone(t *testing.T) {
	s, _ := retiredOnAnalytics(t, "warehouse")
	ref, err := catalog.ParseRef(warehouse)
	require.NoError(t, err)
	f := New(s, connections(t))
	d, retired, err := f.Current(context.Background(), ref, everywhere)
	require.NoError(t, err)
	assert.Nil(t, retired)
	assert.Equal(t, warehouse, d.Reference)
	_, _, err = f.Current(context.Background(), catalog.DatasetRef("trino", "warehouse", "a", "b", "c"), everywhere)
	require.ErrorIs(t, err, catalog.ErrNotFound)
}

func TestLive(t *testing.T) {
	s, old := retiredOnAnalytics(t, "warehouse")
	f := New(s, connections(t))
	ctx := context.Background()
	live, found, err := f.Live(ctx, catalog.ColumnRef(old, "email"), everywhere)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "mcp:column:(trino,warehouse,sales.public.orders,email)", live, "a column's live entry is a column")

	for name, ref := range map[string]catalog.Ref{
		"another kind":                catalog.DatasetRef("api", "billing", "get_invoice"),
		"a definition":                catalog.KeyRef(catalog.KindTag, "pii"),
		"a connection that is gone":   catalog.DatasetRef("trino", "gone", "sales", "public", "orders"),
		"a table cataloged nowhere":   catalog.DatasetRef("trino", "warehouse", "sales", "public", "refunds"),
		"the table on another engine": catalog.DatasetRef("trino", "lakehouse", "sales", "public", "orders"),
	} {
		live, found, err := f.Live(ctx, ref, everywhere)
		require.NoError(t, err, name)
		assert.Empty(t, live, name)
		assert.False(t, found, name)
	}
	var none *Finder
	_, found, err = none.Live(ctx, old, everywhere)
	require.NoError(t, err)
	assert.False(t, found)
}

func TestLivePrefersTheConnectionsOwnEntry(t *testing.T) {
	s := catalogfake.New()
	s.AddDataset("analytics", path)
	own := s.AddDataset("warehouse", path)
	live, found, err := New(s, connections(t)).Live(context.Background(), own, everywhere)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, warehouse, live)
}

func TestElsewhere(t *testing.T) {
	f := New(catalogfake.New(), connections(t))
	assert.Equal(t, []string{analytics}, f.Elsewhere(warehouse))
	assert.Equal(t, []string{"mcp:column:(trino,warehouse,a.b.c,d)"}, f.Elsewhere("mcp:column:(trino,analytics,a.b.c,d)"))
	assert.Equal(t, []string{}, f.Elsewhere("mcp:tag:pii"))
	assert.Equal(t, []string{}, f.Elsewhere("not a reference"))
}

type failing struct{ *catalogfake.Store }

func (failing) LiveCopies(context.Context, string, string, []string) ([]string, error) {
	return nil, errors.New("db down")
}

func TestAFailedLookupIsReported(t *testing.T) {
	s, old := retiredOnAnalytics(t, "warehouse")
	_, _, err := New(failing{s}, connections(t)).Current(context.Background(), old, everywhere)
	require.ErrorContains(t, err, "db down", "a retired entry is never served as current because the lookup failed")
}
