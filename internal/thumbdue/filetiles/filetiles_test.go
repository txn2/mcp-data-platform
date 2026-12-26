package filetiles

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/thumbtypes"
)

// TestRule: the rule a sweep is recorded under follows the renderer
// generation, and nothing else changes it between two starts.
func TestRule(t *testing.T) {
	assert.Equal(t, rule(1), rule(1))
	assert.NotEqual(t, rule(1), rule(2))
}

func TestSkipped(t *testing.T) {
	reason, limit := Skipped("text/markdown", thumbtypes.DefaultSourceLimit+1)
	assert.Equal(t, thumbtypes.SkippedOverSourceLimit, reason)
	assert.EqualValues(t, thumbtypes.DefaultSourceLimit, limit)
	reason, _ = Skipped("text/markdown", 10)
	assert.Empty(t, reason)
}
