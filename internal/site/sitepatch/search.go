package sitepatch

import "github.com/txn2/mcp-data-platform/pkg/textpatch"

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
	// PathPattern narrows the files searched, "" for every one (#3689).
	PathPattern string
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

// Covers reports whether the search reads the file at a path: the files a
// patch with the same pattern would change.
func (p Page) Covers(name string) bool {
	return p.PathPattern == "" || Matches(p.PathPattern, name)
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
	// Matching is every file with a match and how many it has, in path order
	// and at most MaxMatching of them; MatchingTotal is how many there are
	// (#3689).
	Matching      []FileCount `json:"matching_files"`
	MatchingTotal int         `json:"matching_files_total"`
}

// FileCount is one file and how many matches it has.
type FileCount struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// MaxMatching is how many files a search lists with their counts.
const MaxMatching = 200

// name counts a file that matches, and lists it while there is room.
func (t *TreeMatches) name(f *FileMatches) {
	t.Count += f.Count
	t.Truncated = t.Truncated || f.Truncated
	t.MatchingTotal++
	if t.MatchingTotal <= MaxMatching {
		t.Matching = append(t.Matching, FileCount{Path: f.Path, Count: f.Count})
	}
}

// Collect adds each file's matches, nil for a file with none, past those the
// page skips, in the order found, up to limit, and sets NextOffset when more remain. Count
// is every match, on every page.
func (t *TreeMatches) Collect(found []*FileMatches, page Page, limit int) {
	if limit <= 0 {
		limit = textpatch.DefaultLocateLimit
	}
	t.Files, t.Matching = []FileMatches{}, []FileCount{}
	reported, skip, more := 0, page.Offset, false
	for _, f := range found {
		if f == nil {
			continue
		}
		t.name(f)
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
		shown := *f
		shown.Matches = matches
		shown.Truncated = f.Truncated || len(matches) < len(f.Matches)
		t.Files = append(t.Files, shown)
	}
	if more {
		t.Truncated, t.NextOffset = true, page.Offset+reported
	}
}
