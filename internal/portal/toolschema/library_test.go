package toolschema

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// TestEveryLibraryIsOffered (#3567): manage_resource and the destination every
// export shares offer each library the permission rule has.
func TestEveryLibraryIsOffered(t *testing.T) {
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	for name, raw := range map[string]string{
		"manage_resource": string(ManageResource), "resource destination": toolkit.ResourceDestinationSchema,
	} {
		require.NoError(t, json.Unmarshal([]byte(raw), &schema), name)
		assert.Equal(t, libscope.All(), schema.Properties["scope"].Enum, name)
	}
}
