package enrichment

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// choosySource refuses a query that writes.
type choosySource struct{ stubSource }

func (*choosySource) Check(_ string, params map[string]any) error {
	if q, _ := params["sql_template"].(string); strings.HasPrefix(q, "DELETE") {
		return errors.New("the query may only read")
	}
	return nil
}

// offStore keeps why the platform turned a rule off.
type offStore struct {
	stubMemoryStore
	off map[string]string
	err error
}

func (s *offStore) TurnOff(_ context.Context, r Rule, reason string) error {
	s.off[r.ID] = reason
	return s.err
}

func query(sql string) Action {
	return Action{Source: SourceTrino, Operation: "query", Parameters: map[string]any{"connection": "wh", "sql_template": sql, "id": "$.response.store_id"}}
}

func TestTurnOffRefused(t *testing.T) {
	sources := NewSourceRegistry()
	sources.Register(&choosySource{stubSource{name: SourceTrino, operations: []string{"query"}}})
	sources.Register(&stubSource{name: "datahub", operations: []string{"get"}})
	store := &offStore{off: map[string]string{}, rules: []Rule{
		{ID: "reads", Enabled: true, EnrichAction: query("SELECT 1")},
		{ID: "writes", Name: "Clean up", Enabled: true, EnrichAction: query("DELETE FROM t")},
		{ID: "off already", EnrichAction: query("DELETE FROM t")},
		{ID: "unknown operation", Enabled: true, EnrichAction: Action{Source: "datahub", Operation: "drop"}},
		{ID: "source not here", Enabled: true, EnrichAction: Action{Source: "s3", Operation: "get"}},
	}}
	require.NoError(t, TurnOffRefused(t.Context(), store, sources))
	require.Len(t, store.off, 2)
	assert.Contains(t, store.off["writes"], "the query may only read")
	assert.Contains(t, store.off["unknown operation"], `datahub has no operation "drop"`)

	store.err = errors.New("the database is away")
	require.ErrorIs(t, TurnOffRefused(t.Context(), store, sources), store.err)
	store.listErr = errors.New("no rules")
	require.ErrorIs(t, TurnOffRefused(t.Context(), store, sources), store.listErr)
	require.NoError(t, TurnOffRefused(t.Context(), &stubMemoryStore{listErr: errors.New("not asked")}, sources), "a store that cannot turn one off")
}

// A trial says what the rule would add, and leaves the sample as it was.
func TestTry(t *testing.T) {
	var answer any = []map[string]any{{"city": "Oslo"}, {"city": "Bergen"}}
	var fails error
	sources := NewSourceRegistry()
	sources.Register(&stubSource{name: SourceTrino, operations: []string{"query"}, respond: func(string, map[string]any) (any, error) { return answer, fails }})
	rule := Rule{
		EnrichAction: query("SELECT city"), MergeStrategy: Merge{Kind: MergePath, Path: "store"},
		WhenPredicate: Predicate{Kind: PredicateResponseContains, Paths: []string{"$.store_id", "$.day"}},
	}
	sample := map[string]any{"store_id": "s7", "day": "monday", "store": "old"}
	got := sources.Try(t.Context(), rule, CallContext{}, sample)
	assert.True(t, got.Applies)
	assert.True(t, got.Replaces)
	assert.True(t, got.HasAdded)
	require.NotNil(t, got.Rows)
	assert.Equal(t, 2, *got.Rows)
	assert.Equal(t, map[string]any{"id": "s7"}, got.Values, "neither the connection nor the query is a value")
	merged, ok := got.Response.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, answer, merged["store"])
	assert.Equal(t, "old", sample["store"])

	fails = errors.New("table not found")
	got = sources.Try(t.Context(), rule, CallContext{}, sample)
	assert.Contains(t, got.Error, "table not found")
	assert.False(t, got.HasAdded)
	assert.Nil(t, got.Rows)
	assert.NotEmpty(t, got.Warnings)
	assert.Equal(t, any(sample), got.Response, "the assistant gets the answer unchanged")

	got = sources.Try(t.Context(), rule, CallContext{}, map[string]any{"day": "monday"})
	assert.False(t, got.Applies)
	assert.Equal(t, []string{"$.store_id"}, got.Missing)
	assert.False(t, got.Replaces)
	rule.WhenPredicate = Predicate{}
	assert.Empty(t, sources.Try(t.Context(), rule, CallContext{}, map[string]any{"day": "monday"}).Missing, "a rule for every answer asks for nothing")
}

func TestCheckLimits(t *testing.T) {
	long := strings.Repeat("é", MaxNameLength+1)
	paths := make([]string, MaxPredicatePaths+1)
	for want, r := range map[string]Rule{
		"the name of a rule can have up to 200": {Name: long},
		"the query can have up to 20000":        {EnrichAction: query(strings.Repeat("x", MaxQueryLength+1))},
		"a rule can ask for up to 20 fields":    {WhenPredicate: Predicate{Paths: paths}},
		"the name in the answer can have":       {MergeStrategy: Merge{Path: "two words"}},
	} {
		require.ErrorContains(t, r.CheckLimits(Rule{}), want)
		require.NoError(t, r.CheckLimits(r), "what is stored already may stay: %s", want)
	}
	assert.NoError(t, Rule{Name: long[:2*MaxNameLength], MergeStrategy: Merge{Path: "store_7"}}.CheckLimits(Rule{}))
	assert.Equal(t, "r1", Rule{ID: "r1"}.Label())
	assert.Equal(t, `"Stores"`, Rule{ID: "r1", Name: "Stores"}.Label())
}
