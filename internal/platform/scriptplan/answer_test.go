package scriptplan

import (
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
)

// TestWhatAHeldCallAnswers is a success with nothing in it, said to be planned.
func TestWhatAHeldCallAnswers(t *testing.T) {
	for tool, key := range map[string]string{"api_invoke_endpoint": "body", "graphql_query": "data", "trino_execute": "rows"} {
		res := plannedAnswer(tool)
		fields, ok := res.StructuredContent.(map[string]any)
		require.True(t, ok)
		assert.Contains(t, fields, key)
		assert.Equal(t, true, fields["planned"])
		text, ok := res.Content[0].(*mcp.TextContent)
		require.True(t, ok)
		assert.True(t, json.Valid([]byte(text.Text)))
	}
	batch := plannedStatement("appdb.batch", map[string]any{"statements": []any{"a", "b"}})
	assert.Contains(t, batch, "planned")
	assert.Len(t, callrun.Answered(map[string]any{"f": func() {}}).Content, 1, "what JSON cannot say is answered as nothing")
}
