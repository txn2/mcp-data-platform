package trashapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/libraryapi"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// ClaimsOf reads what the caller of a request may do with files.
type ClaimsOf func(*http.Request) (*resource.Claims, error)

// Files restores and removes the files in Trash.
type Files struct {
	Trash  *resourcetrash.Store
	Claims ClaimsOf
	// Restored and Purged are told of a file afterwards, to serve it again and
	// to record what was done.
	Restored, Purged func(ctx context.Context, res *resource.Resource, by resource.Claims)
}

var _ libraryapi.Held = (*Files)(nil)

// may reads the file and what the caller may do, refused as not there when
// they may not restore it.
func (f *Files) may(r *http.Request, id string) (*resource.Resource, *resource.Claims, error) {
	claims, err := f.Claims(r)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the caller's permissions: %w", err)
	}
	was, err := f.Trash.Get(r.Context(), id)
	if errors.Is(err, resourcetrash.ErrNotInTrash) || err == nil && !resourcetrash.May(*claims, was) {
		return nil, nil, library.ErrNotDeleted
	}
	if err != nil {
		return nil, nil, fmt.Errorf("reading the file: %w", err)
	}
	return was, claims, nil
}

// Restore puts the file back where it was.
func (f *Files) Restore(r *http.Request, id string) error {
	_, claims, err := f.may(r, id)
	if err != nil {
		return err
	}
	res, err := f.Trash.Restore(r.Context(), id)
	if err != nil {
		return refusal(err)
	}
	f.Restored(r.Context(), res, *claims)
	return nil
}

// Purge removes the file for good.
func (f *Files) Purge(r *http.Request, id string) error {
	was, claims, err := f.may(r, id)
	if err != nil {
		return err
	}
	if err := f.Trash.Purge(r.Context(), id); err != nil {
		return refusal(err)
	}
	f.Purged(r.Context(), was, *claims)
	return nil
}

func refusal(err error) error {
	switch {
	case errors.Is(err, resourcetrash.ErrNotInTrash):
		return library.ErrNotDeleted
	case errors.Is(err, resourcetrash.ErrAddressTaken), errors.Is(err, resourcetrash.ErrLibraryGone):
		return &libraryapi.ConflictError{Reason: err}
	default:
		return fmt.Errorf("changing a file in Trash: %w", err)
	}
}
