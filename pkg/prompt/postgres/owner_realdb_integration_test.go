//go:build integration

package postgres

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// Prompts are found by their owner however the address is written, and by
// nobody else (#3617).
func TestStore_OwnerAddress_RealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	store := New(db)
	add := func(owner, name, text string) string {
		p := &prompt.Prompt{Name: name, Content: text, Scope: prompt.ScopePersonal, OwnerEmail: owner, Source: prompt.SourceOperator, Enabled: true, Status: prompt.StatusDraft}
		require.NoError(t, store.Create(ctx, p))
		return p.ID
	}
	lower, capitals := add("dana@example.com", "weekly", "weekly numbers"), add("Dana@Example.com", "monthly", "monthly numbers")
	add("dan@example.com", "yearly", "yearly numbers")
	add("", "unowned", "unowned numbers")

	for _, who := range []string{"dana@example.com", "Dana@Example.com", "DANA@EXAMPLE.COM"} {
		listed, err := store.List(ctx, prompt.ListFilter{Scope: prompt.ScopePersonal, OwnerEmail: who})
		require.NoError(t, err)
		ids := make([]string, 0, len(listed))
		for _, p := range listed {
			ids = append(ids, p.ID)
		}
		assert.ElementsMatch(t, []string{lower, capitals}, ids, who)
		for name, id := range map[string]string{"weekly": lower, "monthly": capitals} {
			got, err := store.GetPersonal(ctx, who, name)
			require.NoError(t, err)
			require.NotNil(t, got, "%s of %s", name, who)
			assert.Equal(t, id, got.ID)
		}
		found, err := store.Search(ctx, prompt.SearchQuery{QueryText: "numbers", OwnerEmail: who, Limit: 10})
		require.NoError(t, err)
		ids = ids[:0]
		for _, f := range found {
			ids = append(ids, f.Prompt.ID)
		}
		assert.ElementsMatch(t, []string{lower, capitals}, ids, "what search ranks for %s", who)
	}
	for _, who := range []string{"dan@example.com", "ana@example.com", "dana@example.co", ""} {
		got, err := store.GetPersonal(ctx, who, "weekly")
		require.NoError(t, err)
		assert.Nil(t, got, who)
	}

	// Two of one name under two spellings are the person's too: each spelling
	// gets its own, and a third the one written last.
	add("DANA@example.com", "weekly", "newer")
	for who, want := range map[string]string{"dana@example.com": "weekly numbers", "DANA@example.com": "newer", "Dana@example.com": "newer"} {
		got, err := store.GetPersonal(ctx, who, "weekly")
		require.NoError(t, err)
		require.NotNil(t, got, who)
		assert.Equal(t, want, got.Content, who)
	}
}
