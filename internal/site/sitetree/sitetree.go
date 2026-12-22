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
	// FromContent are the pages the environment makes from its content
	// folders, nil for a site that has none (#3094).
	FromContent *ContentPages `json:"from_content,omitempty"`
}

// ContentPages are the pages a dry run's environment makes from the records
// in its content folders (#3094). The publish serves them, so they are listed
// here and never in Added, Changed or Removed.
type ContentPages struct {
	Environment string `json:"environment"`
	// Collections are the content collections they are made from, and
	// Templates the files of the release that make them.
	Collections []string `json:"collections"`
	Templates   []string `json:"templates"`
	// Pages are the first MaxOutputs of them, and Total all of them.
	Pages []string `json:"pages"`
	Total int      `json:"total"`
	// Removed are pages made from content now whose record is gone from the
	// environment's folders; Outputs.Removed lists them too.
	Removed   []string `json:"removed"`
	Truncated bool     `json:"truncated,omitempty"`
}

// NewContentPages lists the pages made from content, and those no longer made.
func NewContentPages(env string, collections, templates, pages, removed []string) *ContentPages {
	out := &ContentPages{
		Environment: env, Collections: orEmpty(collections), Templates: orEmpty(templates), Total: len(pages),
		Pages: orEmpty(pages[:min(len(pages), MaxOutputs)]), Removed: orEmpty(removed[:min(len(removed), MaxOutputs)]),
	}
	out.Truncated = len(pages) > MaxOutputs || len(removed) > MaxOutputs
	return out
}

// ContentPreview is what an environment would serve once a release is
// rendered with its content records, stored nowhere (#3094).
type ContentPreview struct {
	// Files are every file the environment would serve, and Pages the paths
	// of those made from content records.
	Files []site.File
	Pages []string
	// Served is what the environment serves from its content now, nil when it
	// serves the release alone, and WasContent the paths of it made from
	// content.
	Served     []site.File
	WasContent []string
	// Collections are the content collections the pages are made from, and
	// Templates the release's files that make them.
	Collections, Templates []string
}

// DryRun is how many served files a dry run changes and the first of them,
// from release, what the environment serves of the release now, and output,
// what the release would serve. With made, the environment's content render,
// the pages made from content are listed apart and never as removed, and are
// not counted; what is served now is the environment's content render when it
// has one (#3094).
func DryRun(env string, release, output []site.File, made *ContentPreview) (int, *Outputs) {
	if made == nil {
		changed, removed := Delta(release, output)
		return len(changed) + len(removed), NewOutputs(release, changed, removed)
	}
	before := release
	if made.Served != nil {
		before = made.Served
	}
	fromContent, wasContent := pathSet(made.Pages), pathSet(made.WasContent)
	changed, removed := Delta(before, made.Files)
	changed = slices.DeleteFunc(changed, func(f site.File) bool { return fromContent[f.Path] })
	own, gone := []string{}, []string{}
	for _, p := range removed {
		if wasContent[p] {
			gone = append(gone, p)
		} else {
			own = append(own, p)
		}
	}
	out := NewOutputs(before, changed, removed)
	out.FromContent = NewContentPages(env, made.Collections, made.Templates, made.Pages, gone)
	return len(changed) + len(own), out
}

func pathSet(paths []string) map[string]bool {
	out := make(map[string]bool, len(paths))
	for _, p := range paths {
		out[p] = true
	}
	return out
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return slices.Clone(list)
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
// matches, or blocks of whole lines, skipped, in path order, and the Release a first page answered, so
// the pages of one search never mix releases; 0 reads the one the
// environment serves.
type Page struct {
	Offset  int
	Release int
}

// Reach is how many of one file's matches a page of limit needs: those before
// it, its own, and one more to say another page follows. A file searched to
// limit alone gave a page none of its matches past that (#3239).
func (p Page) Reach(limit int) int {
	if limit <= 0 {
		limit = textpatch.DefaultLocateLimit
	}
	return p.Offset + limit + 1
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

// Index is files by path.
func Index(files []site.File) map[string]site.File {
	index := make(map[string]site.File, len(files))
	for _, f := range files {
		index[f.Path] = f
	}
	return index
}

// Files is a release's files beneath a folder prefix, the whole tree for "",
// sorted by path, with the files written from the release's own record.
func Files(rel *site.Release, files []site.File, prefix string) []site.File {
	out := make([]site.File, 0, len(files))
	for _, name := range []string{site.RedirectsFile, site.HeadersFile, site.ApplicationFile} {
		if text, contentType, present := rel.DataFile(name); present && strings.HasPrefix(name, prefix) {
			out = append(out, site.File{Path: name, ContentType: contentType, Size: int64(len(text))})
		}
	}
	for _, f := range files {
		if strings.HasPrefix(f.Path, prefix) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b site.File) int { return strings.Compare(a.Path, b.Path) })
	return out
}
