package projecttool

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// TestFolder (#3567): get's resources_folder is the scope and scope_id the
// library tools take, with how many files are there.
func TestFolder(t *testing.T) {
	ctx := context.Background()
	of := func(id string) *projectView {
		return &projectView{View: &project.View{ID: id}}
	}
	got := of("prj_1")
	require.NoError(t, (&Tool{}).addFolder(ctx, got))
	assert.Nil(t, got.ResourcesFolder, "a deployment with no library names no folder")

	tool := &Tool{CountFiles: func(_ context.Context, id string) (int, error) {
		if id == "broken" {
			return 0, errors.New("down")
		}
		return 3, nil
	}}
	require.NoError(t, tool.addFolder(ctx, got))
	assert.Equal(t, &Folder{Scope: "project", ScopeID: "prj_1", Files: 3}, got.ResourcesFolder)
	require.Error(t, tool.addFolder(ctx, of("broken")))
}
