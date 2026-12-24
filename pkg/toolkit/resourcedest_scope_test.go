package toolkit

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/libscope"
)

// The schema writes the libraries out, since this package imports nothing of
// the platform; this holds it to the one list.
func TestResourceDestinationSchemaNamesEveryLibrary(t *testing.T) {
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal([]byte(ResourceDestinationSchema), &schema))
	assert.Equal(t, libscope.All(), schema.Properties["scope"].Enum)
}
