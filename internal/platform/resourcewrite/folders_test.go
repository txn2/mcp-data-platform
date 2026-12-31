package resourcewrite_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// treeStore is a memStore that moves folders, as the Postgres store does.
type treeStore struct{ *memStore }

func (treeStore) CreateFolder(context.Context, resource.ScopeFilter, string, string) error {
	return nil
}

func (treeStore) DeleteFolder(context.Context, resource.ScopeFilter, string) error { return nil }

func (treeStore) FolderExists(context.Context, resource.ScopeFilter, string) (bool, error) {
	return false, nil
}

func (s treeStore) MoveFolderTree(ctx context.Context, _ resource.FolderRename, moves []resource.Move) error {
	return s.Move(ctx, moves)
}

func (s treeStore) FilesUnder(ctx context.Context, lib resource.ScopeFilter, path string, limit int) ([]resource.Resource, error) {
	found, _, err := s.List(ctx, resource.Filter{Scopes: []resource.ScopeFilter{lib}, Path: path, Limit: limit})
	return found, err
}

func (s treeStore) FolderLevel(ctx context.Context, filter resource.Filter, parent string) ([]resource.Folder, error) {
	filter.Path = parent
	_, total, err := s.List(ctx, filter)
	return []resource.Folder{{Path: parent, Count: total}}, err
}

func (treeStore) FiledAt(context.Context, []string) ([]resource.Resource, error) { return nil, nil }

func (treeStore) FoldersUnder(context.Context, resource.ScopeFilter, string) (int, error) {
	return 1, nil
}

func (treeStore) SitesMounting(context.Context, resource.ScopeFilter, string) ([]string, error) {
	return nil, nil
}

// TestMoveFolderAndDeleteFolder: the writer moves a folder under the caller's
// authority, every file beneath it with it, and refuses what the caller may
// not do; a store that keeps no folders says so on delete (#2836).
func TestMoveFolderAndDeleteFolder(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	lib := resource.ScopeFilter{Scope: resource.ScopeGlobal}
	plain := f.writer
	f.writer = resourcewrite.New(resourcewrite.Deps{
		Store: treeStore{f.store}, Blobs: f.blobs, Bucket: testBucket, URIScheme: testScheme,
		Registered: func(r *resource.Resource) { f.registered = append(f.registered, r) },
	})
	for _, name := range []string{"a.pdf", "b.png"} {
		_, err := f.writer.Create(ctx, resource.NewResource{
			Scope: resource.ScopeGlobal, Path: "mail/2026-11-04/inbox-7-3", Filename: name, DisplayName: name,
			Tags: []string{}, Content: bytes.NewReader([]byte("x")), MIMEType: "text/plain",
		}, admin())
		require.NoError(t, err)
	}
	require.NoError(t, f.writer.MoveFolder(ctx, resource.FolderRename{Library: lib, From: "mail/2026-11-04/inbox-7-3", To: "mail/2026-11-04/abc"}, admin()))
	listed, _, err := f.store.List(ctx, resource.Filter{Scopes: []resource.ScopeFilter{lib}, Path: "mail/2026-11-04/abc"})
	require.NoError(t, err)
	assert.Len(t, listed, 2)

	err = f.writer.MoveFolder(ctx, resource.FolderRename{Library: lib, From: "mail/2026-11-04/abc", To: "mail/x"}, analyst())
	require.Error(t, err, "a caller who cannot write the library cannot move its folders")
	assert.Contains(t, err.Error(), "moving folder mail/2026-11-04/abc")

	err = plain.DeleteFolder(ctx, resource.NewFolder{Library: lib, Path: "mail"}, admin())
	require.ErrorIs(t, err, resource.ErrFoldersUnsupported)
	assert.Contains(t, err.Error(), "deleting folder mail")
}
