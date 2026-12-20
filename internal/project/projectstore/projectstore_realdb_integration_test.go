//go:build integration

package projectstore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestPageArrangementRealDB (#3145): a new project reads an empty order and
// no pin; a lead's order and pin are read back as set, and replaced whole.
func TestPageArrangementRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := New(db)
	p := &project.Project{ID: "prj_arrange", Name: "Arrange", Status: project.StatusActive}
	require.NoError(t, s.Insert(ctx, p, project.Member{Email: "priya@example.com", Role: project.RoleLead, AddedBy: "priya@example.com"}))
	got, err := s.Get(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{}, got.PageOrder)
	assert.Empty(t, got.PinnedPage)

	require.NoError(t, s.SetPageArrangement(ctx, p.ID, []string{"kp_c", "kp_a"}, "kp_b"))
	got, err = s.Get(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"kp_c", "kp_a"}, got.PageOrder)
	assert.Equal(t, "kp_b", got.PinnedPage)

	require.NoError(t, s.SetPageArrangement(ctx, p.ID, []string{}, ""))
	got, err = s.Get(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{}, got.PageOrder)
	assert.Empty(t, got.PinnedPage)
	require.ErrorIs(t, s.SetPageArrangement(ctx, "prj_none", nil, ""), project.ErrNotFound)
}
