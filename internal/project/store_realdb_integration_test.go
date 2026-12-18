//go:build integration

package project

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestFieldUseCountsRealDB (#3097): the grouped count is the projects
// holding a value for each field; a field none holds is absent, a cleared
// value is one fewer, and a deleted field's values are gone with it.
func TestFieldUseCountsRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := NewStore(db)
	region := &Field{ID: "fld_region", Label: "Region", Type: FieldText, Visibility: VisibleTeam, Options: []string{}}
	launch := &Field{ID: "fld_launch", Label: "Launch date", Type: FieldDate, Visibility: VisibleTeam, Options: []string{}}
	require.NoError(t, s.SaveField(ctx, region, "admin@example.com"))
	require.NoError(t, s.SaveField(ctx, launch, "admin@example.com"))
	for i := range 12 {
		p := &Project{ID: fmt.Sprintf("prj_%02d", i), Name: fmt.Sprintf("Project %d", i), Status: StatusActive}
		require.NoError(t, s.Insert(ctx, p, Member{Email: "priya@example.com", Role: RoleLead, AddedBy: "priya@example.com"}))
		require.NoError(t, s.SetValues(ctx, p.ID, map[string]string{region.ID: "East"}, "priya@example.com"))
	}

	counts, err := s.FieldUseCounts(ctx)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"fld_region": 12}, counts, "a field no project holds is absent")

	require.NoError(t, s.SetValues(ctx, "prj_00", map[string]string{region.ID: ""}, "priya@example.com"))
	counts, err = s.FieldUseCounts(ctx)
	require.NoError(t, err)
	assert.Equal(t, 11, counts["fld_region"], "a cleared value is one fewer")

	require.NoError(t, s.DeleteField(ctx, region.ID))
	counts, err = s.FieldUseCounts(ctx)
	require.NoError(t, err)
	assert.Empty(t, counts, "a deleted field's values go with it")
}

// TestPageArrangementRealDB (#3145): a new project reads an empty order and
// no pin; a lead's order and pin are read back as set, and replaced whole.
func TestPageArrangementRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := NewStore(db)
	p := &Project{ID: "prj_arrange", Name: "Arrange", Status: StatusActive}
	require.NoError(t, s.Insert(ctx, p, Member{Email: "priya@example.com", Role: RoleLead, AddedBy: "priya@example.com"}))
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
	require.ErrorIs(t, s.SetPageArrangement(ctx, "prj_none", nil, ""), ErrNotFound)
}
