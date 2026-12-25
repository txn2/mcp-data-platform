package scriptsrc

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// What a site's media mount reads (#2591): whether a caller may mount a
// folder, and the file a mounted path names. A mount is a publishing act
// checked once, when it is made: the site's audience then reads the folder's
// files through it, as a declared reference grants an asset's readers.

// CheckFolder refuses a folder the caller may not read, or one the library
// does not hold. A library the caller cannot see is reported as absent, so the
// refusal reveals nothing about it.
//
// A folder the caller may write to is accepted before it holds any file
// (#3007): they are the one who would file there, so a site can mount the
// folder its uploads will land in and serve each file from the moment it
// arrives. The rule is the one an upload into that folder meets
// (resource.Claims.CanWriteFolder). Anyone else mounts only a folder that is
// there.
func (r *Reader) CheckFolder(ctx context.Context, lib resource.ScopeFilter, folder string, claims resource.Claims) error {
	folder = strings.Trim(folder, pathSep)
	if !resource.CanSeeLibrary(claims, lib) {
		return fmt.Errorf("folder %s: %w", folder, ErrNotFound)
	}
	if claims.CanWriteFolder(lib.Scope, lib.ScopeID, folder) {
		return nil
	}
	if fs, ok := r.store.(resource.FolderStore); ok {
		exists, err := fs.FolderExists(ctx, lib, folder)
		if err != nil {
			return fmt.Errorf(errFolder, folder, err)
		}
		if exists {
			return nil
		}
	}
	page, _, err := r.store.List(ctx, resource.Filter{Scopes: []resource.ScopeFilter{lib}, Path: folder, Limit: 1})
	if err != nil {
		return fmt.Errorf(errFolder, folder, err)
	}
	if len(page) == 0 {
		return fmt.Errorf("folder %s: %w", folder, ErrNotFound)
	}
	return nil
}

// Look is how many files a folder has, with the names of the first few. It is
// ErrClosed for a library the caller cannot open, and ErrNotFound for a folder
// that is not there.
func (r *Reader) Look(ctx context.Context, lib resource.ScopeFilter, folder string, claims resource.Claims, names int) (first []string, total int, err error) {
	if !resource.CanSeeLibrary(claims, lib) {
		return nil, 0, ErrClosed
	}
	folder = strings.Trim(folder, pathSep)
	page, total, err := r.store.List(ctx, resource.Filter{Scopes: []resource.ScopeFilter{lib}, Path: folder, Limit: names, Sort: resource.SortName})
	if err != nil {
		return nil, 0, fmt.Errorf(errFolder, folder, err)
	}
	for i := range page {
		first = append(first, page[i].Filename)
	}
	if total > 0 {
		return first, total, nil
	}
	fs, ok := r.store.(resource.FolderStore)
	if !ok {
		return nil, 0, ErrNotFound
	}
	exists, err := fs.FolderExists(ctx, lib, folder)
	if err != nil {
		return nil, 0, fmt.Errorf(errFolder, folder, err)
	}
	if !exists {
		return nil, 0, ErrNotFound
	}
	return nil, 0, nil
}

// AtPath is the file at tail ("folder/sub/name.jpg") in one library, nil when
// there is none. It checks no caller: what a mount serves was decided when it
// was made.
//
// Only a file filed at that path now is served. The store also answers the
// URI a file was moved away from, so its old links keep working; a mount does
// not follow that, or a file moved out of a mounted folder, into a library
// the site's audience could never read, would still be served at its old
// address. A tail no file can be filed at (bytes that are not UTF-8, a NUL or
// another control character) names nothing, and is not looked up.
func (r *Reader) AtPath(ctx context.Context, lib resource.ScopeFilter, tail string) (*resource.Resource, error) {
	if !fileableTail(tail) {
		return nil, nil //nolint:nilnil // no file can be at that path
	}
	uri := resource.URIInLibrary(r.scheme, lib.Scope, lib.ScopeID, tail)
	res, err := r.store.GetByURI(ctx, uri)
	if resource.IsNotFound(err) {
		return nil, nil //nolint:nilnil // no file at that path
	}
	if err != nil {
		return nil, fmt.Errorf("reading the managed resource: %w", err)
	}
	if res.URI != uri || res.Scope != lib.Scope || res.ScopeID != lib.ScopeID {
		return nil, nil //nolint:nilnil // the file was moved away from that path
	}
	return res, nil
}

// fileableTail reports whether a file can be filed at tail: UTF-8 text with
// no control character, which is all a resource path or name ever holds.
func fileableTail(tail string) bool {
	if !utf8.ValidString(tail) {
		return false
	}
	return !strings.ContainsFunc(tail, unicode.IsControl)
}

// Blobs is the store the library's bytes are kept in, and its bucket.
func (r *Reader) Blobs() (blobs resource.S3Client, bucket string) { return r.blobs, r.bucket }
