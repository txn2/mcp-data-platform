package versionread

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// history is an asset's kept versions, newest first.
type history struct {
	kept             []int
	total            int
	readErr, listErr error
}

func (h history) GetByVersion(_ context.Context, _ string, version int) (*portaldomain.AssetVersion, error) {
	if h.readErr != nil {
		return nil, h.readErr
	}
	for _, n := range h.kept {
		if n == version {
			return &portaldomain.AssetVersion{Version: n, S3Key: fmt.Sprintf("v%d", n), ContentType: "text/markdown"}, nil
		}
	}
	return nil, fmt.Errorf("reading the version: %w", sql.ErrNoRows)
}

func (h history) ListByAsset(context.Context, string, int, int) ([]portaldomain.AssetVersion, int, error) {
	rows := make([]portaldomain.AssetVersion, 0, len(h.kept))
	for _, n := range h.kept {
		rows = append(rows, portaldomain.AssetVersion{Version: n})
	}
	return rows, max(h.total, len(rows)), h.listErr
}

func text(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	require.NotNil(t, res)
	require.True(t, res.IsError)
	tc, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	return tc.Text
}

var (
	editor = Reach{Newest: 6, History: true, Editor: true}
	reader = Reach{Newest: 3, History: true}
)

func published() *portaldomain.Asset {
	return &portaldomain.Asset{ID: "a1", CurrentVersion: 6, PublishedVersion: 3, S3Key: "v6", ContentType: "text/markdown"}
}

func TestAt_AnEditorReadsAnyKeptVersion(t *testing.T) {
	store := history{kept: []int{6, 5, 4, 3}}
	for version, want := range map[int]string{0: "v6", 6: "v6", 4: "v4", 3: "v3"} {
		got, refused := At(t.Context(), store, published(), editor, version)
		require.Nil(t, refused, version)
		assert.Equal(t, want, got.S3Key, version)
	}
}

func TestAt_AReaderReadsOnlyUpToTheirOwn(t *testing.T) {
	store := history{kept: []int{6, 5, 4, 3, 2}}
	for version, want := range map[int]string{0: "v3", 3: "v3", 2: "v2"} {
		got, refused := At(t.Context(), store, published(), reader, version)
		require.Nil(t, refused, version)
		assert.Equal(t, want, got.S3Key, version)
	}
	_, missing := At(t.Context(), store, published(), reader, 99)
	for _, version := range []int{4, 5, 6} {
		got, refused := At(t.Context(), store, published(), reader, version)
		assert.Nil(t, got)
		assert.Contains(t, text(t, refused), "you are served version 3 of this asset, and can read no later one")
		assert.Equal(t, text(t, missing), text(t, refused), "version %d reads as one that never existed", version)
	}
	_, refused := At(t.Context(), store, published(), Reach{Newest: 3}, 2)
	assert.Contains(t, text(t, refused), "you are served version 3 of this asset, and can read no other", "without history an earlier version is refused too")
}

func TestAt_NamesTheVersionsKept(t *testing.T) {
	for name, tc := range map[string]struct {
		store   history
		version int
		want    string
	}{
		"past retention":     {history{kept: []int{6, 5, 4}}, 1, "does not keep version 1; it keeps versions 4 to 6"},
		"never saved":        {history{kept: []int{6, 5, 4}}, 9, "does not keep version 9; it keeps versions 4 to 6"},
		"more than a page":   {history{kept: []int{6, 5}, total: 400}, 1, "versions 5 to 6 and earlier ones"},
		"unlistable":         {history{listErr: errors.New("down")}, 1, "does not keep version 1"},
		"not a number":       {history{}, -1, "version -1 is not a version number"},
		"store out of reach": {history{readErr: errors.New("connection reset")}, 4, "failed to read version 4"},
	} {
		_, refused := At(t.Context(), tc.store, published(), editor, tc.version)
		assert.Contains(t, text(t, refused), tc.want, name)
	}
}

func TestAt_AServedVersionThatCannotBeReadIsAnError(t *testing.T) {
	_, refused := At(t.Context(), history{readErr: errors.New("connection reset")}, published(), reader, 0)
	assert.Contains(t, text(t, refused), "failed to read asset content")
}

func TestRanges(t *testing.T) {
	assert.Equal(t, "version 4", ranges([]int{4}))
	assert.Equal(t, "versions 1, 4 to 6", ranges([]int{6, 5, 4, 1}))
	assert.Equal(t, "versions 1 to 2, 9", ranges([]int{9, 2, 1}))
}
