// Package sitepatch works out an edit of several files of a site as one change
// (#2948): the same edits across a folder, or different edits for files that
// are named. Either every edit resolves or there is no change.
package sitepatch

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// MaxFiles is how many files one edit reads.
const MaxFiles = 500

const (
	parallelReads = 8
	maxNamed      = 20 // the failures a refusal spells out
)

// FileEdits is the edits of one named file, by its path from the site's root,
// or, with Create, a file the change adds with its whole Content (#2978). A
// create naming a path the site already holds is refused, so it never
// replaces a file.
type FileEdits struct {
	Path    string           `json:"path"`
	Edits   []textpatch.Edit `json:"edits,omitempty"`
	Create  bool             `json:"create,omitempty"`
	Content string           `json:"content,omitempty"`
}

// Tree is the source being edited. Files are those under the reference.
type Tree struct {
	Files []site.File
	Text  func(ctx context.Context, name string) (body, contentType string, err error)
	// Clean is a path as the site holds it, or why it cannot be one.
	Clean func(name string) (string, error)
}

// Request is the edits. Named and Edits exclude each other.
type Request struct {
	Folder      string
	Edits       []textpatch.Edit
	PathPattern string
	Named       []FileEdits
	MaxBytes    int
}

// Change is one file the edits change; Created is a file the change adds.
type Change struct {
	Path        string
	ContentType string
	Result      textpatch.Result
	Created     bool
}

// Result is what the edits come to. Unmatched counts the files of a folder no
// edit matched, NotRead those that are not text.
type Result struct {
	Changes   []Change
	Unmatched int
	NotRead   int
}

// file is one file's work and what came of it.
type file struct {
	path  string
	edits []textpatch.Edit
	named bool
	// create is the content of a file the change adds, nil for an edit.
	create *string
	result textpatch.Result
	ctype  string
	// matched are the edits, of a folder's, that this file matched.
	matched []int
	err     error
}

// Apply works out the edits, writing nothing.
func Apply(ctx context.Context, tree Tree, req Request) (*Result, error) {
	out := &Result{}
	files, err := targets(tree, req, out)
	if err != nil {
		return nil, err
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelReads)
	for _, f := range files {
		g.Go(func() error { return f.apply(gctx, tree, req.MaxBytes) })
	}
	if err := g.Wait(); err != nil {
		return nil, err //nolint:wrapcheck // says which file
	}
	if err := failures(files); err != nil {
		return nil, err
	}
	if err := unused(req, files); err != nil {
		return nil, err
	}
	for _, f := range files {
		if !f.named && len(f.matched) == 0 {
			out.Unmatched++
			continue
		}
		out.Changes = append(out.Changes, Change{Path: f.path, ContentType: f.ctype, Result: f.result, Created: f.create != nil})
	}
	return out, nil
}

// targets is the files to edit.
func targets(tree Tree, req Request, out *Result) ([]*file, error) {
	switch {
	case len(req.Named) > 0 && (len(req.Edits) > 0 || req.PathPattern != ""):
		return nil, bad("send file_edits, each with its own edits, or edits for the files of a folder, not both")
	case len(req.Named) > 0:
		return namedFiles(tree, req)
	case len(req.Edits) == 0:
		return nil, bad("edits is required")
	}
	if err := CheckPattern(req.PathPattern); err != nil {
		return nil, err
	}
	files := matching(tree, req, out)
	if len(files) == 0 {
		return nil, bad("no text file here matches")
	}
	return files, bounded(len(files))
}

// CheckPattern refuses a path pattern that does not read as one.
func CheckPattern(pattern string) error {
	if _, err := path.Match(strings.ReplaceAll(pattern, "**", "x"), ""); err != nil {
		return bad("path_pattern %q does not read as a pattern: * is any part of a name, ** any folders", pattern)
	}
	return nil
}

// matching is the tree's text files the pattern matches.
func matching(tree Tree, req Request, out *Result) []*file {
	var files []*file
	for _, f := range tree.Files {
		// The site's own rules are edited by name: an edit meant for pages
		// would land in them.
		if site.IsDataFile(f.Path) || !Matches(req.PathPattern, f.Path) {
			continue
		}
		if !contenttype.IsTextual(f.ContentType) || req.MaxBytes > 0 && f.Size > int64(req.MaxBytes) {
			out.NotRead++
			continue
		}
		files = append(files, &file{path: f.Path, edits: req.Edits})
	}
	return files
}

func namedFiles(tree Tree, req Request) ([]*file, error) {
	seen := map[string]bool{}
	held := make(map[string]bool, len(tree.Files))
	for _, f := range tree.Files {
		held[f.Path] = true
	}
	files := make([]*file, 0, len(req.Named))
	for _, n := range req.Named {
		name, err := tree.Clean(n.Path)
		switch {
		case err != nil:
			return nil, bad("%v", err)
		case !strings.HasPrefix(name, req.Folder):
			return nil, bad("%q is outside %q, the folder path names; a path is from the site's root", name, req.Folder)
		case seen[name]:
			return nil, bad("%q is listed twice; give it one list of edits", name)
		}
		seen[name] = true
		f, err := namedFile(name, n, held[name], req.MaxBytes)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, bounded(len(files))
}

// namedFile is one named entry's work: its edits, or the file it creates.
func namedFile(name string, n FileEdits, exists bool, maxBytes int) (*file, error) {
	if !n.Create {
		if n.Content != "" {
			return nil, bad("%q has content but no create: content is the whole of a file the change adds; set create: true for a new path, or send edits", name)
		}
		if len(n.Edits) == 0 {
			return nil, bad("%q has no edits", name)
		}
		return &file{path: name, edits: n.Edits, named: true}, nil
	}
	switch {
	case len(n.Edits) > 0:
		return nil, bad("%q is created with its whole content, so it takes no edits", name)
	case exists:
		return nil, bad("%q already exists, so it is not created: edit it with edits, nothing was written", name)
	case maxBytes > 0 && len(n.Content) > maxBytes:
		return nil, bad("%q is %d bytes, past the %d a site file may be", name, len(n.Content), maxBytes)
	}
	content := n.Content
	return &file{path: name, named: true, create: &content}, nil
}

func bounded(n int) error {
	if n > MaxFiles {
		return bad("that is %d files, and one call edits at most %d; narrow it with path_pattern or a folder", n, MaxFiles)
	}
	return nil
}

// diffContext is the lines of context a created file's diff shows.
const diffContext = 3

// apply edits one file. An edit that cannot be made is the file's failure; only
// a file that cannot be read stops the rest.
func (f *file) apply(ctx context.Context, tree Tree, maxBytes int) error {
	if f.create != nil {
		f.ctype = site.ServedType(f.path)
		f.result = textpatch.Result{
			Body: *f.create, Edits: []textpatch.EditResult{}, Diff: textpatch.UnifiedDiff("", *f.create, diffContext),
			SizeBytes: len(*f.create), Lines: strings.Count(*f.create, "\n") + 1,
		}
		return nil
	}
	body, ctype, err := tree.Text(ctx, f.path)
	if err != nil {
		if f.named {
			f.err = err
			return nil
		}
		return err
	}
	f.ctype = ctype
	opts := textpatch.Options{Syntax: textpatch.SyntaxForContentType(ctype), MaxResultBytes: maxBytes}
	if f.named {
		f.result, f.err = textpatch.Apply(body, f.edits, opts)
		return nil
	}
	f.applyMatching(body, opts)
	return nil
}

// applyMatching makes the edits of a folder that match this file, leaving out
// those with nothing here to match.
func (f *file) applyMatching(body string, opts textpatch.Options) {
	edits, which := slices.Clone(f.edits), make([]int, len(f.edits))
	for i := range which {
		which[i] = i
	}
	for len(edits) > 0 {
		res, err := textpatch.Apply(body, edits, opts)
		var miss *textpatch.Error
		if errors.As(err, &miss) && missing(miss.Code) && miss.EditIndex >= 0 {
			edits = slices.Delete(edits, miss.EditIndex, miss.EditIndex+1)
			which = slices.Delete(which, miss.EditIndex, miss.EditIndex+1)
			continue
		}
		f.result, f.err, f.matched = res, err, which
		return
	}
}

// missing reports whether a code says the file holds nothing the edit names.
func missing(code string) bool {
	return code == textpatch.CodeNoMatch || code == textpatch.CodeSectionNotFound || code == textpatch.CodeNoStructure
}

// failures is every file's failure as one refusal, nil for none.
func failures(files []*file) error {
	var bad []*file
	for _, f := range files {
		if f.err != nil {
			bad = append(bad, f)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	lines := make([]string, 0, len(bad))
	names := make([]string, 0, len(bad))
	for i, f := range bad {
		if i < maxNamed {
			lines = append(lines, fmt.Sprintf("%s: %v", f.path, f.err))
		} else {
			names = append(names, f.path)
		}
	}
	msg := strings.Join(lines, "; ")
	if len(names) > 0 {
		msg += "; and also " + strings.Join(names, ", ")
	}
	out := &textpatch.Error{
		Code: textpatch.CodeBadEdit, EditIndex: -1, Message: "nothing was written. " + msg,
		Hint: "Correct the edits of the files named and send the whole call again.",
	}
	if first, ok := errors.AsType[*textpatch.Error](bad[0].err); ok {
		out.Code = first.Code
	}
	return out
}

// unused refuses an edit of a folder that matched none of its files.
func unused(req Request, files []*file) error {
	if len(req.Named) > 0 {
		return nil
	}
	used := make([]bool, len(req.Edits))
	for _, f := range files {
		for _, i := range f.matched {
			used[i] = true
		}
	}
	for i, ok := range used {
		if !ok {
			return &textpatch.Error{
				Code: textpatch.CodeNoMatch, EditIndex: i, Message: fmt.Sprintf("matches nothing in any of the %d files; nothing was written", len(files)),
				Hint: "Find the text with action=locate on the same reference.",
			}
		}
	}
	return nil
}

func bad(format string, args ...any) error {
	return &textpatch.Error{Code: textpatch.CodeBadEdit, EditIndex: -1, Message: fmt.Sprintf(format, args...)}
}

// slash separates the parts of a path.
const slash = "/"

// Matches reports whether a path matches a pattern, as every path does "". One
// with no slash matches a file's name in any folder; one with a slash matches
// the path from the site's root, where ** is any folders.
func Matches(pattern, name string) bool {
	switch {
	case pattern == "":
		return true
	case !strings.Contains(pattern, slash):
		ok, _ := path.Match(pattern, path.Base(name))
		return ok
	}
	return matchParts(strings.Split(strings.TrimPrefix(pattern, slash), slash), strings.Split(name, slash))
}

// matchParts matches part by part, keeping which prefixes of the name the
// pattern so far reaches, so a pattern of many ** stays cheap.
func matchParts(pattern, name []string) bool {
	reach := append(make([]bool, len(name)), false)
	reach[0] = true
	for _, p := range pattern {
		next := append(make([]bool, len(name)), false)
		for i := range reach {
			if p == "**" {
				next[i] = reach[i] || i > 0 && next[i-1]
				continue
			}
			if i == 0 || !reach[i-1] {
				continue
			}
			next[i], _ = path.Match(p, name[i-1])
		}
		reach = next
	}
	return reach[len(name)]
}
