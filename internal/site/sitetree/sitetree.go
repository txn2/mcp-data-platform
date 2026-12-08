// Package sitetree holds what reading or publishing a release's files reports:
// what a search across a tree matched, and the served files a publish changes.
package sitetree

import (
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
}

// Collect adds each file's matches, nil for a file with none, up to limit of
// them.
func (t *TreeMatches) Collect(found []*FileMatches, limit int) {
	if limit <= 0 {
		limit = textpatch.DefaultLocateLimit
	}
	t.Files = []FileMatches{}
	reported := 0
	for _, f := range found {
		if f == nil {
			continue
		}
		t.Count += f.Count
		t.Truncated = t.Truncated || f.Truncated
		if reported >= limit {
			t.Truncated = true
			continue
		}
		if room := limit - reported; len(f.Matches) > room {
			f.Matches, f.Truncated, t.Truncated = f.Matches[:room], true, true
		}
		reported += len(f.Matches)
		t.Files = append(t.Files, *f)
	}
}
