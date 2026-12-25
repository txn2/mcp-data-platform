package resourcewrite

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Delete moves a managed resource to Trash (#3349), returning the record as it
// was (#1665).
//
// The authority is the authority to change the file, which is the same rule
// replacing its content meets: the person who uploaded it, or an administrator
// of the library it is filed in. Deleting is not a stronger authority than
// overwriting, and what is deleted can be restored for as long as it is in
// Trash.
//
// What still points at the file is deliberately not consulted here. That
// question is the caller's to ask and to put to whoever is deleting, because
// the answer is a warning rather than a rule: the surface that asks it decides
// what to do with the answer, and this is the one place the delete itself
// happens for every surface that reaches it.
func (w *Writer) Delete(ctx context.Context, id string, claims resource.Claims) (*resource.Resource, error) {
	return w.remove(ctx, id, claims, func(res *resource.Resource) error { return w.deps.Remove(ctx, res, claims) })
}

// Erase removes a file for good, with its content: for the files the platform
// itself writes and clears away, such as the parts of a compacted window, which
// nobody deleted and nobody would look for in Trash.
func (w *Writer) Erase(ctx context.Context, id string, claims resource.Claims) (*resource.Resource, error) {
	return w.remove(ctx, id, claims, func(res *resource.Resource) error { return resource.DeleteResource(ctx, w.deps, res) })
}

// Purge deletes a file in Trash for good, its content first (#3349). there is
// false when Trash has no such file that the caller may delete.
func (w *Writer) Purge(ctx context.Context, id string, claims resource.Claims) (gone *resource.Resource, there bool, err error) {
	if w.trash == nil {
		return nil, false, nil
	}
	gone, there, err = w.trash.Erase(ctx, id, claims)
	if err != nil {
		return nil, there, fmt.Errorf("could not delete the managed resource for good: %w", err)
	}
	if there && w.deletes != nil {
		w.deletes.RecordPurge(ctx, gone, claims)
	}
	return gone, there, nil
}

func (w *Writer) remove(ctx context.Context, id string, claims resource.Claims, gone func(*resource.Resource) error) (*resource.Resource, error) {
	res, err := w.Get(ctx, id, claims)
	if err != nil {
		return nil, err
	}
	if !resource.CanModifyResource(claims, res) {
		return nil, fmt.Errorf("you cannot delete a file in %s: %w",
			ScopePhrase(res.Scope, res.ScopeID), ErrRefused)
	}
	if err := gone(res); err != nil {
		return nil, fmt.Errorf("could not delete the managed resource: %w", err)
	}
	w.unregister(res)
	w.deps.RecordDeleted(ctx, res, claims)
	return res, nil
}

// unregister takes the deleted resource out of the MCP resource list and tells
// connected clients the list moved. Without it a client that has already listed
// goes on offering a file that is gone.
func (w *Writer) unregister(res *resource.Resource) {
	if w.unregistered != nil {
		w.unregistered(res.URI)
	}
}
