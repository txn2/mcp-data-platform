package applisting

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
)

// An entry counts an application's parts and names none of them, and its
// lists are [] when there is nothing in them (#3043).
func TestOf(t *testing.T) {
	app := &application.Application{ID: "app_1", Name: "shop", Parts: []application.Part{{ID: "orders-api"}, {ID: "storefront"}}}
	entry := Of(app)
	entry.Counts = Unknown()
	raw, err := json.Marshal(entry)
	require.NoError(t, err)
	text := string(raw)
	assert.Contains(t, text, `"part_count":2`)
	assert.Contains(t, text, `"environments":[]`)
	assert.Contains(t, text, `"known":false`)
	assert.Contains(t, text, `"migrations":[]`)
	assert.NotContains(t, text, "orders-api")

	app.Environments = []application.Environment{{Name: "prod"}}
	assert.Equal(t, app.Environments, Of(app).Environments)
}
