package sources

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTrinoSource_RunsOnlyReads covers #3466: what a stored rule holds is
// judged again when it runs, and nothing reaches the connection.
func TestTrinoSource_RunsOnlyReads(t *testing.T) {
	ran := []string{}
	s := NewTrinoSource(func(_ context.Context, _, sql string) ([]map[string]any, error) {
		ran = append(ran, sql)
		return nil, nil
	})
	params := func(sql string) map[string]any {
		return map[string]any{"connection": "warehouse", "sql_template": sql, "id": "7"}
	}
	for _, sql := range []string{"DELETE FROM stores WHERE id = :id", "SELECT :id; DROP TABLE stores"} {
		_, err := s.Execute(context.Background(), "query", params(sql))
		require.ErrorContains(t, err, "only a single read-only statement")
		require.ErrorContains(t, s.Check("query", params(sql)), "only a single read-only statement")
	}
	assert.Empty(t, ran)

	_, err := s.Execute(context.Background(), "query", params("SELECT /* :id */ :id;"))
	require.NoError(t, err)
	assert.Equal(t, []string{"SELECT /* :id */ '7'"}, ran)
}

func TestSourceChecks(t *testing.T) {
	trino, cat := NewTrinoSource(nil), NewCatalogSource(nil)
	require.ErrorContains(t, trino.Check("query", map[string]any{"sql_template": "SELECT 1"}), "connection")
	require.ErrorContains(t, trino.Check("query", map[string]any{"connection": "w"}), "sql_template")
	require.ErrorContains(t, trino.Check("drop", nil), "not supported")
	require.ErrorContains(t, trino.Check("query", map[string]any{"connection": "w", "sql_template": "SELECT :id"}), ":id")
	require.NoError(t, trino.Check("query", map[string]any{"connection": "w", "sql_template": "SELECT :id", "id": "$.response.id"}))

	require.NoError(t, cat.Check("get_dataset", map[string]any{"reference": "$.response.ref"}))
	require.NoError(t, cat.Check("get_definition", map[string]any{"reference": "mcp:tag:pii"}))
	require.Error(t, cat.Check("get_definition", map[string]any{"reference": "Region"}))
	require.ErrorContains(t, cat.Check("get_dataset", nil), "reference")
	require.ErrorContains(t, cat.Check("drop", nil), "not supported")
}
