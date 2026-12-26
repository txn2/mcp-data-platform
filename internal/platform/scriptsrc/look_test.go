package scriptsrc

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Look tells a library that is closed to the caller from a folder that is not
// there, and an empty folder from both.
func TestLook(t *testing.T) {
	_, lib := fixture()
	lib.files["bin"].Path, lib.files["bin"].Filename = "x", "logo.png"
	global := resource.ScopeFilter{Scope: resource.ScopeGlobal}
	files := listing{library: lib}
	known := folders{listing: files, exists: map[string]bool{"new": true}}

	first, total, err := New(known, blobs{}, "bucket", "").Look(t.Context(), global, "/x/", jane, 3)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, []string{"logo.png"}, first)

	first, total, err = New(known, blobs{}, "bucket", "").Look(t.Context(), global, "new", jane, 3)
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, first)

	_, _, err = New(known, blobs{}, "bucket", "").Look(t.Context(), global, "gone", jane, 3)
	require.ErrorIs(t, err, ErrNotFound)
	_, _, err = New(files, blobs{}, "bucket", "").Look(t.Context(), global, "new", jane, 3)
	require.ErrorIs(t, err, ErrNotFound, "a library that knows files only has no empty folder")
	other := resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "someone-else"}
	_, _, err = New(known, blobs{}, "bucket", "").Look(t.Context(), other, "x", jane, 3)
	require.ErrorIs(t, err, ErrClosed)

	down := errors.New("down")
	_, _, err = New(listing{library: lib, listErr: down}, blobs{}, "bucket", "").Look(t.Context(), global, "x", jane, 3)
	require.ErrorIs(t, err, down)
	known.err = down
	_, _, err = New(known, blobs{}, "bucket", "").Look(t.Context(), global, "new", jane, 3)
	assert.ErrorIs(t, err, down)
}
