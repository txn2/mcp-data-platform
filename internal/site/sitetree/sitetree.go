// Package sitetree holds what reading or publishing a release's files reports:
// what a search across a tree matched, and the served files a publish changes.
package sitetree

import (
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// MaxOutputs is how many paths a dry run lists (#2920).
const MaxOutputs = 100

// Outputs are the served files a publish would add, change or remove, the first
// MaxOutputs of them.
type Outputs struct {
	Added     []string `json:"added"`
	Changed   []string `json:"changed"`
	Removed   []string `json:"removed"`
	Truncated bool     `json:"truncated,omitempty"`
}

// NewOutputs lists what differs from the files served before.
func NewOutputs(before, differs []site.File, removed []string) *Outputs {
	held := make(map[string]bool, len(before))
	for _, f := range before {
		held[f.Path] = true
	}
	out := &Outputs{Added: []string{}, Changed: []string{}, Removed: []string{}}
	for _, f := range differs {
		if held[f.Path] {
			out.add(&out.Changed, f.Path)
		} else {
			out.add(&out.Added, f.Path)
		}
	}
	for _, p := range removed {
		out.add(&out.Removed, p)
	}
	return out
}

func (o *Outputs) add(list *[]string, p string) {
	if len(o.Added)+len(o.Changed)+len(o.Removed) >= MaxOutputs {
		o.Truncated = true
		return
	}
	*list = append(*list, p)
}

// Listing is the files under a reference, one page of them.
type Listing struct {
	Environment string      `json:"environment"`
	Release     int         `json:"version"`
	Files       []site.File `json:"files"`
	Total       int         `json:"total"`
	Truncated   bool        `json:"truncated"`
}

// Under is the paths in a folder, every one for "".
func Under(paths []string, folder string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if strings.HasPrefix(p, folder) {
			out = append(out, p)
		}
	}
	return out
}

// FileMatches is what a search found in one file.
type FileMatches struct {
	Path      string            `json:"path"`
	Count     int               `json:"count"`
	Matches   []textpatch.Match `json:"matches"`
	Truncated bool              `json:"truncated,omitempty"`
}

// Page is which page of a search across a tree to answer (#2979): Offset
// matches skipped, in path order, and the Release a first page answered, so
// the pages of one search never mix releases; 0 reads the one the
// environment serves.
type Page struct {
	Offset  int
	Release int
}

// TreeMatches is a search across a tree. FilesSkipped counts what was not
// searched, so a search that could not reach a file does not read as a clean
// result.
type TreeMatches struct {
	Environment  string        `json:"environment"`
	Release      int           `json:"version"`
	Files        []FileMatches `json:"files"`
	Count        int           `json:"count"`
	FilesScanned int           `json:"files_scanned"`
	FilesSkipped int           `json:"files_skipped"`
	Truncated    bool          `json:"truncated"`
	// NextOffset is the offset the next page of matches starts at, 0 when
	// this page reaches the last of them (#2979).
	NextOffset int `json:"next_offset,omitempty"`
}

// Collect adds each file's matches, nil for a file with none, up to limit of
// them.
func (t *TreeMatches) Collect(found []*FileMatches, limit int) {
	t.CollectFrom(found, 0, limit)
}

// CollectFrom adds each file's matches after the first offset of them, in
// the order found, up to limit, and sets NextOffset when more remain. Count
// is every match, on every page.
func (t *TreeMatches) CollectFrom(found []*FileMatches, offset, limit int) {
	if limit <= 0 {
		limit = textpatch.DefaultLocateLimit
	}
	t.Files = []FileMatches{}
	reported, skip, more := 0, offset, false
	for _, f := range found {
		if f == nil {
			continue
		}
		t.Count += f.Count
		t.Truncated = t.Truncated || f.Truncated
		matches := f.Matches
		if skip >= len(matches) {
			skip -= len(matches)
			continue
		}
		matches, skip = matches[skip:], 0
		if reported >= limit {
			more = true
			continue
		}
		if room := limit - reported; len(matches) > room {
			matches, more = matches[:room], true
		}
		reported += len(matches)
		page := *f
		page.Matches = matches
		page.Truncated = f.Truncated || len(matches) < len(f.Matches)
		t.Files = append(t.Files, page)
	}
	if more {
		t.Truncated, t.NextOffset = true, offset+reported
	}
}

// Delta is what target changes from base, and the paths it no longer holds.
func Delta(base, target []site.File) (changed []site.File, removed []string) {
	before := make(map[string]site.File, len(base))
	for _, f := range base {
		before[f.Path] = f
	}
	changed = []site.File{}
	for _, f := range target {
		if prior, ok := before[f.Path]; !ok || prior.SHA256 != f.SHA256 || prior.ContentType != f.ContentType {
			changed = append(changed, f)
		}
		delete(before, f.Path)
	}
	for p := range before {
		removed = append(removed, p)
	}
	slices.Sort(removed)
	return changed, removed
}

// ChangedPaths is every source path that differs between two trees.
func ChangedPaths(base, target []site.File) []string {
	changed, removed := Delta(base, target)
	out := removed
	for _, f := range changed {
		out = append(out, f.Path)
	}
	return out
}
