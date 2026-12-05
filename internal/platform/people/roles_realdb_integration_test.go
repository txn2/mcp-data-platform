//go:build integration

package people

// Real-Postgres test for #2902 (migration 000287): roles assigned to a person
// are stored, read into the snapshot, removed, refused with the reserved
// persona prefix by the table itself, and go when the person does.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestAssignedRoles_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO users (email, last_seen_at) VALUES ('kim@example.com', NOW())`)
	require.NoError(t, err)
	store := NewStore(db)

	added, err := store.AddRole(ctx, "kim@example.com", "finance-reports", "ana@example.com")
	require.NoError(t, err)
	assert.True(t, added)
	added, err = store.AddRole(ctx, "kim@example.com", "finance-reports", "ana@example.com")
	require.NoError(t, err)
	assert.False(t, added, "a held role is not added twice")
	_, err = store.AddRole(ctx, "kim@example.com", "quarter-close", "ana@example.com")
	require.NoError(t, err)

	roles, err := store.AssignedRoles(ctx, "kim@example.com")
	require.NoError(t, err)
	require.Len(t, roles, 2)
	assert.Equal(t, "finance-reports", roles[0].Role)
	assert.Equal(t, "ana@example.com", roles[0].By)
	assert.NotNil(t, roles[0].At)

	snap, err := store.Load(ctx)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"finance-reports", "quarter-close"}, snap.Roles["kim@example.com"])

	_, err = store.AddRole(ctx, "kim@example.com", "platform-persona:admin", "ana@example.com")
	require.Error(t, err, "the table refuses the reserved prefix whatever writes it")
	_, err = store.AddRole(ctx, "kim@example.com", "two words", "ana@example.com")
	require.Error(t, err)
	_, err = store.AddRole(ctx, "nobody@example.com", "x", "ana@example.com")
	require.Error(t, err, "a role belongs to a person in the directory")

	removed, err := store.RemoveRole(ctx, "kim@example.com", "quarter-close")
	require.NoError(t, err)
	assert.True(t, removed)
	removed, err = store.RemoveRole(ctx, "kim@example.com", "quarter-close")
	require.NoError(t, err)
	assert.False(t, removed)

	_, err = db.ExecContext(ctx, `DELETE FROM users WHERE email = 'kim@example.com'`)
	require.NoError(t, err)
	roles, err = store.AssignedRoles(ctx, "kim@example.com")
	require.NoError(t, err)
	assert.Equal(t, []AssignedRole{}, roles, "a person's roles go with them")
}
