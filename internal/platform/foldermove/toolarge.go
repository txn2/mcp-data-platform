package foldermove

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// TooLarge is what is in a folder with more files than one move carries, for
// the refusal to say what can be moved instead (#3730).
type TooLarge struct {
	Files int `json:"files" example:"61340"`
	Limit int `json:"limit" example:"20000"`
	// Direct is how many files are in the folder itself. They are moved by
	// naming them, AtOnce in one call.
	Direct int `json:"direct" example:"1204"`
	AtOnce int `json:"at_once" example:"500"`
	// Folders are up to 20 of the folders directly in it, by name, those
	// without a file last, and MoreFolders is how many more there are.
	Folders     []Inside `json:"folders"`
	MoreFolders int      `json:"more_folders,omitempty"`
}

// Inside is a folder directly in one that is too large, with how many files it
// holds at every depth.
type Inside struct {
	Path  string `json:"path" example:"documentation/drawings"`
	Files int    `json:"files" example:"31016"`
}

// fits counts the files of the folder and refuses more than one move carries.
// The files are counted and not read: a folder is counted by one grouped
// statement whatever its size.
//
// The refusal names the folders in it. Only a caller who may move the folder
// gets this far, and the folders of a library are listed to whoever can see it.
func (m Mover) fits(ctx context.Context, reader Reader, at Place) error {
	level, err := reader.FolderLevel(ctx, resource.Filter{Scopes: []resource.ScopeFilter{at.Library}}, at.Path)
	if err != nil {
		return fmt.Errorf("counting the files of the folder: %w", err)
	}
	if len(level) == 0 || level[0].Count <= MaxFiles {
		return nil
	}
	large := tooLarge(level[0], level[1:])
	refused := refuse(http.StatusConflict, nil, "%s", largeWords(at.Path, address(m.Deps.URIScheme, at), large))
	refused.TooLarge = large
	return refused
}

// tooLarge describes a folder by the folders directly in it.
func tooLarge(folder resource.Folder, in []resource.Folder) *TooLarge {
	out := &TooLarge{Files: folder.Count, Limit: MaxFiles, Direct: folder.Count, AtOnce: bulkroute.MaxItems, Folders: []Inside{}}
	for _, f := range in {
		out.Direct -= f.Count
		out.Folders = append(out.Folders, Inside{Path: f.Path, Files: f.Count})
	}
	slices.SortStableFunc(out.Folders, func(a, b Inside) int { return cmp.Compare(min(b.Files, 1), min(a.Files, 1)) })
	if more := len(out.Folders) - maxNamed; more > 0 {
		out.MoreFolders, out.Folders = more, out.Folders[:maxNamed]
	}
	return out
}

// largeWords is the refusal of a folder with too many files, and what works in
// place of it.
func largeWords(path, address string, l *TooLarge) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q has %d files, and one move carries up to %d. Nothing was moved.", path, l.Files, l.Limit)
	byReference := fmt.Sprintf("list the folder and move the files it lists by reference, up to %d in one call, until none is left.", l.AtOnce)
	if len(l.Folders) == 0 {
		return b.String() + " It has no folders in it: " + byReference
	}
	fmt.Fprintf(&b, " Move the folders in %s one at a time: %s.", address, l.named())
	if l.Direct > 0 {
		verb := "are"
		if l.Direct == 1 {
			verb = "is"
		}
		fmt.Fprintf(&b, " %d %s %s in none of them: once those are moved, %s", l.Direct, plural(l.Direct, "file"), verb, byReference)
	}
	return b.String()
}

// named is the folders with their number of files, and how many are left out.
func (l *TooLarge) named() string {
	parts := make([]string, 0, len(l.Folders))
	for _, f := range l.Folders {
		size := fmt.Sprintf("%d %s", f.Files, plural(f.Files, "file"))
		if f.Files > l.Limit {
			size += ", more than one move carries"
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", f.Path[strings.LastIndex(f.Path, "/")+1:], size))
	}
	if l.MoreFolders > 0 {
		return fmt.Sprintf("%s and %d more %s", strings.Join(parts, ", "), l.MoreFolders, plural(l.MoreFolders, "folder"))
	}
	return strings.Join(parts, ", ")
}
