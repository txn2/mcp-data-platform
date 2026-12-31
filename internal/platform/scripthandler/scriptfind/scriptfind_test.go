package scriptfind

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Every word has to be in what the dialog shows, the first line of the
// description among it, and the rest of the description is not searched.
func TestMatching(t *testing.T) {
	all := func() []script.Script {
		return []script.Script{
			{ID: "2", Name: "refund-limit", DisplayName: "Refund limit", Description: "Asks for an approval\nover a hidden amount", OwnerEmail: "dana@example.com"},
			{ID: "1", Name: "night-rule", Description: "Refuses at night", OwnerEmail: "lee@example.com"},
		}
	}
	for search, want := range map[string][]string{
		"": {"1", "2"}, "APPROVAL dana": {"2"}, "approval lee": {}, "hidden": {}, "night": {"1"},
		"example": {}, "lee@example.com": {"1"}, "at": {"1"}, "limit": {"2"},
	} {
		got, projects, err := Matching(context.Background(), all(), search)
		require.NoError(t, err)
		assert.Empty(t, projects)
		ids := make([]string, 0, len(got))
		for _, sc := range got {
			ids = append(ids, sc.ID)
		}
		assert.Equal(t, want, ids, "search %q", search)
	}
	assert.Equal(t, "One", FirstLine("\n One \nTwo"))
}
