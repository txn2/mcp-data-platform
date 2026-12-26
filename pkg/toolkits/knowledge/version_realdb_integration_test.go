//go:build integration

package knowledge

import (
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/memory"
)

// A decision that names the version it was made on is not written on another
// one, and one that names none is written as before.
func TestDecidingOnTheVersionThatWasRead_RealDB(t *testing.T) {
	store := NewMemoryInsightAdapter(memory.NewPostgresStore(testdb.New(t)))
	tk, err := New("test", store)
	require.NoError(t, err)
	tk.SetApplyConfig(ApplyConfig{Enabled: true}, NewPostgresChangesetStore(testdb.New(t)), nil)
	ctx := ctxWithUser("lena@example.com", "sess", "admin")
	add := func(id string) string {
		require.NoError(t, store.Insert(ctx, Insight{
			ID: id, CapturedBy: "ann@example.com", Category: "correction", Confidence: "high", Status: StatusPending,
			InsightText: "The load is done by 5 AM.", EntityURNs: []string{"mcp:dataset:(trino,warehouse,hive.sales.orders)"},
		}))
		in, err := store.Get(ctx, id)
		require.NoError(t, err)
		require.NotEmpty(t, in.Version)
		return in.Version
	}
	decide := func(action, version string, ids ...string) (map[string]any, bool) {
		res, _, err := tk.handleApplyKnowledge(ctx, &mcp.CallToolRequest{}, applyKnowledgeInput{Action: action, InsightIDs: ids, Version: version})
		require.NoError(t, err)
		if res.IsError {
			return nil, true
		}
		return parseJSONResult(t, res), false
	}
	status := func(id string) string {
		in, err := store.Get(ctx, id)
		require.NoError(t, err)
		return in.Status
	}

	for action, after := range map[string]string{"approve": StatusApproved, "reject": StatusRejected, "supersede": StatusSuperseded} {
		id := "of-" + action
		read := add(id)
		require.NoError(t, store.Update(ctx, id, InsightUpdate{InsightText: "The load is done by 9 AM on Mondays."}))
		out, _ := decide(action, read, id)
		assert.Equal(t, float64(0), out["updated"])
		assert.Contains(t, out["errors"].([]any)[0], "changed by ann@example.com")
		assert.Equal(t, StatusPending, status(id), "nothing is written")
		in, err := store.Get(ctx, id)
		require.NoError(t, err)
		out, _ = decide(action, in.Version, id)
		assert.Equal(t, float64(1), out["updated"], "%v", out)
		assert.Equal(t, after, status(id))
		out, _ = decide(action, in.Version, id)
		assert.Contains(t, out["errors"].([]any)[0], "changed by lena@example.com", "who decided before is said")
	}
	add("plain")
	require.NoError(t, store.Update(ctx, "plain", InsightUpdate{InsightText: "The load is done by noon."}))
	out, _ := decide("approve", "", "plain")
	assert.Equal(t, float64(1), out["updated"], "without a version nothing is compared")

	_, refused := decide("approve", "x", "plain", "of-approve")
	assert.True(t, refused, "one version cannot be that of two")
	_, refused = decide("bulk_review", "x")
	assert.True(t, refused)

	// Two decide at once on what both read: the store lets one through.
	read := add("both")
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i, to := range []string{StatusApproved, StatusRejected} {
		wg.Go(func() { results[i] = store.UpdateStatus(basedon.With(ctx, read), "both", to, "lena@example.com", "") })
	}
	wg.Wait()
	stale := &basedon.StaleError{}
	if results[0] == nil {
		require.ErrorAs(t, results[1], &stale)
		assert.Equal(t, StatusApproved, status("both"))
	} else {
		require.ErrorAs(t, results[0], &stale)
		require.NoError(t, results[1])
		assert.Equal(t, StatusRejected, status("both"))
	}
	require.ErrorIs(t, store.UpdateStatus(basedon.With(ctx, read), "none", StatusApproved, "lena@example.com", ""), memory.ErrRecordNotFound)
}
