package resource

import (
	"context"
	"errors"
)

// folderStore is the mock store with a listing that filters the way the real
// one does: a folder and everything beneath it, inside one library.
type folderStore struct{ *mockStore }

func newFolderStore() *folderStore { return &folderStore{mockStore: newMockStore()} }

// fileAt puts a resource in the fixture library at one path, addressed the way
// the platform would have minted it.
func (f *folderStore) fileAt(id, path, filename, owner string) *Resource {
	r := &Resource{
		ID: id, Scope: ScopeUser, ScopeID: "sub-1", Path: path,
		Filename: filename, DisplayName: filename,
		URI:         BuildURI("mcp", ScopeUser, "sub-1", path, filename),
		UploaderSub: owner,
	}
	f.resources[id] = r
	return r
}

func folderDeps(store Store) Deps { return Deps{Store: store, URIScheme: "mcp"} }

// brokenListStore fails only the listing, so the route's failure branch is
// reached with every other read intact.
type brokenListStore struct{ *folderStore }

func (*brokenListStore) List(context.Context, Filter) ([]Resource, int, error) {
	return nil, 0, errors.New("reading folder contents: postgres is unreachable")
}
