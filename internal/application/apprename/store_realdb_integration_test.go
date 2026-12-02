//go:build integration

package apprename

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRealDB_RenameKeepsTheIDAndRefusesATakenName is #2875's application
// rename on a real database: the same id under the new name, another
// application's name refused, and a record renamed meanwhile refused.
func TestRealDB_RenameKeepsTheIDAndRefusesATakenName(t *testing.T) {
	db := testdb.New(t)
	s := NewStore(db)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_1', 'shop-dev', 'sam@example.com', 'sam@example.com')`,
		`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_2', 'intake', 'lee@example.com', 'lee@example.com')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	h, err := s.Holder(ctx, "intake")
	require.NoError(t, err)
	assert.Equal(t, "application", h)
	h, err = s.Holder(ctx, "shop")
	require.NoError(t, err)
	assert.Empty(t, h)

	require.ErrorIs(t, s.Rename(ctx, "app_1", "shop-dev", "intake"), application.ErrNameTaken)
	require.NoError(t, s.Rename(ctx, "app_1", "shop-dev", "shop"))
	var name string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT name FROM applications WHERE id = 'app_1'`).Scan(&name))
	assert.Equal(t, "shop", name)
	assert.Error(t, s.Rename(ctx, "app_1", "shop-dev", "store"), "no longer named shop-dev")
}
