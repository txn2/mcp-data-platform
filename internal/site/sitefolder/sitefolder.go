// Package sitefolder reads every text file of a site's folder in one answer
// (#2963). An answer holds whole files only, up to a byte limit, and says
// where the next one continues.
package sitefolder

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

const (
	// ProgramBytes is the most an answer to a script or a REST caller holds.
	ProgramBytes = 4 << 20
	// MaxFiles is how many files one answer considers.
	MaxFiles = 2000

	parallelReads = 8
	batchFiles    = 64
	// envelope is the part of a model's result budget kept for what is not
	// files: the answer's own fields, and what the platform adds to a result.
	envelope = 4 << 10
	minBytes = 4 << 10
)

// Limit is how many bytes of files an answer holds, for a caller whose result
// is held to budget; a budget of 0 is a program's.
func Limit(budget int) int {
	if budget <= 0 {
		return ProgramBytes
	}
	return min(max(budget-envelope, minBytes), ProgramBytes)
}

// Tree is the files of one release under the folder, and how one is read.
type Tree struct {
	Files []site.File
	Text  func(ctx context.Context, name string) (body, contentType string, err error)
}

// Request is which of them to read.
type Request struct {
	// Match narrows the files.
	Match func(path string) bool
	// Offset is how many matching files earlier answers covered.
	Offset int
	// Limit is the answer's size in bytes.
	Limit int
}

// File is one file, whole.
type File struct {
	Path        string `json:"path"`
	ContentType string `json:"content_type"`
	Content     string `json:"content"`
}

// Skipped is a file the answer leaves out, and why.
type Skipped struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Reason string `json:"reason"`
}

// Result is one answer. Next is the Offset of the one after it, and is set
// only when More is.
type Result struct {
	Files   []File
	Skipped []Skipped
	Total   int
	More    bool
	Next    int
}

const notText = "not a text file"

// Read answers req. A file is skipped when it is not text or is too large to
// return whole; every other file is in exactly one of the answers that follow
// each other by Offset.
func Read(ctx context.Context, tree Tree, req Request) (*Result, error) {
	files := make([]site.File, 0, len(tree.Files))
	for _, f := range tree.Files {
		if req.Match == nil || req.Match(f.Path) {
			files = append(files, f)
		}
	}
	slices.SortFunc(files, func(a, b site.File) int { return strings.Compare(a.Path, b.Path) })
	out := &answer{limit: req.Limit, res: Result{Files: []File{}, Skipped: []Skipped{}, Total: len(files)}}
	at := min(max(req.Offset, 0), len(files))
	stop := min(at+MaxFiles, len(files))
	for at < stop {
		batch := out.batch(files[at:stop])
		bodies, err := texts(ctx, tree, batch, req.Limit)
		if err != nil {
			return nil, err
		}
		n := out.take(batch, bodies)
		at += n
		if n < len(batch) {
			break
		}
	}
	if out.res.More = at < len(files); out.res.More {
		out.res.Next = at
	}
	return &out.res, nil
}

// answer is an answer being filled.
type answer struct {
	res   Result
	used  int
	limit int
}

// batch is the files read next: at least one, and no more than the room left
// could hold, so a folder larger than an answer is not read past it.
func (a *answer) batch(files []site.File) []site.File {
	room := int64(a.limit - a.used)
	n := 0
	for n < len(files) && n < batchFiles && (n == 0 || room > 0) {
		if tooLarge(files[n], a.limit) == "" {
			room -= files[n].Size
		}
		n++
	}
	return files[:n]
}

// texts is each file's text, "" for one that is skipped.
func texts(ctx context.Context, tree Tree, files []site.File, limit int) ([]File, error) {
	out := make([]File, len(files))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelReads)
	for i, f := range files {
		if tooLarge(f, limit) != "" {
			continue
		}
		g.Go(func() error {
			body, ctype, err := tree.Text(gctx, f.Path)
			if err != nil {
				return fmt.Errorf("reading %s: %w", f.Path, err)
			}
			out[i] = File{Path: f.Path, ContentType: ctype, Content: body}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err //nolint:wrapcheck // says which file
	}
	return out, nil
}

// tooLarge is why a file is skipped without being read, "" when it is not.
func tooLarge(f site.File, limit int) string {
	switch {
	case !contenttype.IsTextual(f.ContentType):
		return notText
	case f.Size > int64(limit):
		return largeReason(limit)
	}
	return ""
}

func largeReason(limit int) string {
	return fmt.Sprintf("larger than one answer holds (%d bytes); read it alone with get_content, by line_start and line_end if need be", limit)
}

// take adds files until one does not fit, and returns how many it dealt with.
func (a *answer) take(files []site.File, read []File) int {
	for i, f := range files {
		why := tooLarge(f, a.limit)
		size := 0
		if why == "" {
			if size = encoded(read[i]); size > a.limit {
				why = largeReason(a.limit)
			}
		}
		if why != "" {
			s := Skipped{Path: f.Path, Size: f.Size, Reason: why}
			if !a.add(encoded(s)) {
				return i
			}
			a.res.Skipped = append(a.res.Skipped, s)
			continue
		}
		if !a.add(size) {
			return i
		}
		a.res.Files = append(a.res.Files, read[i])
	}
	return len(files)
}

// add counts n bytes, false when they do not fit. The first entry always does,
// so every answer moves on.
func (a *answer) add(n int) bool {
	if a.used > 0 && a.used+n > a.limit {
		return false
	}
	a.used += n
	return true
}

// encoded is an entry's size in the answer: JSON, where a quote or a newline
// is two bytes.
func encoded(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return len(b) + 1
}
