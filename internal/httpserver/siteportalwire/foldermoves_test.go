package siteportalwire

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/foldermove"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

type namesSites struct{ names foldermove.SiteNames }

func (n *namesSites) SetFolderSites(names foldermove.SiteNames) { n.names = names }

func TestBindFolderSites(t *testing.T) {
	kit := &namesSites{}
	bindFolderSites([]any{"no folders here", kit}, func(context.Context, *resource.Claims, []string) ([]string, int, error) {
		return []string{"docs"}, 1, nil
	})
	require.NotNil(t, kit.names)
	names, others, err := kit.names(context.Background(), nil, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"docs"}, names)
	assert.Equal(t, 1, others)
}

// The sites a caller can open are named, the rest counted, and one deleted
// since is neither.
func TestOpenNames(t *testing.T) {
	claims := &resource.Claims{Email: "a@example.com"}
	names, others, err := openNames(&someSites{opens: map[string]bool{"s1": true}})(t.Context(), claims, []string{"s1", "s2", "gone"})
	require.NoError(t, err)
	assert.Equal(t, []string{"name-of-s1"}, names)
	assert.Equal(t, 1, others)
	down := errors.New("down")
	_, _, err = openNames(&someSites{findErr: down})(t.Context(), claims, []string{"s1"})
	require.ErrorIs(t, err, down)
	assert.Nil(t, folderSites(&platform.Platform{}))
}
