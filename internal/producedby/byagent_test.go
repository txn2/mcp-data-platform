package producedby

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// A tool call acts for a person, whichever client made it; a person at the
// portal, or calling the REST surface themselves, acts as themselves (#3159).
func TestByAgent(t *testing.T) {
	assert.False(t, ByAgent(context.Background()))
	for source, want := range map[string]bool{"mcp": true, "script": true, "rest": false, "admin": false} {
		assert.Equal(t, want, ByAgent(mcpcontext.WithSource(context.Background(), source)), source)
	}
}
