package scriptsrc

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func TestBytes(t *testing.T) {
	r, lib := fixture()
	got, err := r.Bytes(t.Context(), lib.files["bin"], 3)
	require.NoError(t, err)
	assert.Equal(t, []byte{0xff, 0xfe, 0x00}, got, "bytes that are no text are read as they are")
	_, err = r.Bytes(t.Context(), lib.files["bin"], 2)
	require.ErrorContains(t, err, "more than the 2 this reads")
	_, err = r.Bytes(t.Context(), &resource.Resource{URI: "mcp://global/gone", S3Key: "gone"}, 100)
	assert.Error(t, err)
}

// many is a library of n files below one folder, handed out a page at a time.
type many struct {
	*library
	n   int
	err error
}

func (m many) List(_ context.Context, f resource.Filter) ([]resource.Resource, int, error) {
	if m.err != nil && f.Offset > 0 {
		return nil, 0, m.err
	}
	out := []resource.Resource{}
	for i := f.Offset; i < min(f.Offset+f.Limit, m.n); i++ {
		out = append(out, resource.Resource{Path: f.Path, Filename: "f"})
	}
	return out, m.n, nil
}

func TestFolder(t *testing.T) {
	_, lib := fixture()
	lib.files = map[string]*resource.Resource{
		"a": {Path: "photos", Filename: "a.jpg"}, "b": {Path: "photos/may", Filename: "b.jpg"}, "c": {Path: "other", Filename: "c.jpg"},
	}
	global := resource.ScopeFilter{Scope: resource.ScopeGlobal}
	got, err := New(listing{library: lib}, blobs{}, "bucket", "").Folder(t.Context(), global, "/photos/", jane)
	require.NoError(t, err)
	paths := make([]string, 0, len(got))
	for _, f := range got {
		paths = append(paths, f.Path)
	}
	assert.ElementsMatch(t, []string{"a.jpg", "may/b.jpg"}, paths)

	got, err = New(many{library: lib, n: folderPage + 7}, blobs{}, "bucket", "").Folder(t.Context(), global, "photos", jane)
	require.NoError(t, err)
	assert.Len(t, got, folderPage+7, "a folder of more than one page is read to its end")
	_, err = New(many{library: lib, n: maxFolderFiles + 1}, blobs{}, "bucket", "").Folder(t.Context(), global, "photos", jane)
	require.ErrorContains(t, err, "holds more than")
	down := errors.New("down")
	_, err = New(many{library: lib, n: folderPage + 7, err: down}, blobs{}, "bucket", "").Folder(t.Context(), global, "photos", jane)
	require.ErrorIs(t, err, down, "half a folder is not the folder")
	_, err = New(listing{library: lib}, blobs{}, "bucket", "").Folder(t.Context(), resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "someone-else"}, "photos", jane)
	assert.ErrorIs(t, err, ErrNotFound)
}
