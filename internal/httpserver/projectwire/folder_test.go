package projectwire

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// countingStore answers a listing's total for one library.
type countingStore struct {
	resource.Store
	asked resource.Filter
}

func (s *countingStore) List(_ context.Context, f resource.Filter) ([]resource.Resource, int, error) {
	s.asked = f
	return nil, 7, nil
}

func TestCountFiles(t *testing.T) {
	assert.Nil(t, countFiles(nil))
	store := &countingStore{}
	n, err := countFiles(store)(context.Background(), "prj_1")
	require.NoError(t, err)
	assert.Equal(t, 7, n)
	assert.Equal(t, []resource.ScopeFilter{{Scope: resource.ScopeProject, ScopeID: "prj_1"}}, store.asked.Scopes)
}

// oneProject holds prj_1 alone.
type oneProject struct{ project.Repo }

func (oneProject) Get(_ context.Context, id string) (*project.Project, error) {
	switch id {
	case "prj_1":
		return &project.Project{ID: id}, nil
	case "broken":
		return nil, errors.New("down")
	}
	return nil, project.ErrNotFound
}

func TestProjectExists(t *testing.T) {
	exists := projectExists(oneProject{})
	for id, want := range map[string]bool{"prj_1": true, "prj_2": false} {
		got, err := exists(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, want, got, id)
	}
	_, err := exists(context.Background(), "broken")
	assert.Error(t, err)
}
