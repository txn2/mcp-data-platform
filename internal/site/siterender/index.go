package siterender

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/site/sitebuild"
)

// The inputs that are not files: everything in one _data folder, and the front
// matter of every page.
const (
	inputData  = "data:"
	inputPages = "site:pages"
	// recordFile is the key a record carries its own file under.
	recordFile = "_file"
)

// Entry is one output and everything it read, as it read it: a dependency
// recorded when the page ran cannot miss what the page actually used.
type Entry struct {
	Output string   `json:"output"`
	Source string   `json:"source"`
	Inputs []string `json:"inputs"`
	// Build is the compiler version a compiled output was built under.
	Build string `json:"build,omitempty"`
}

// indexVersion names what a render's output is a function of beyond its tree: a
// new version of the renderer or its engine renders everything again.
const indexVersion = reviewedEngine + "/2"

// Index is what a render produced and what produced it.
type Index struct {
	Version string  `json:"version"`
	Entries []Entry `json:"entries"`
	// Builds are each compiled entry's report (#2783), compared with the
	// render before.
	Builds []sitebuild.Report `json:"builds,omitempty"`
	// Warnings are what the tree holds or reads to no effect (#2960).
	Warnings []Warning `json:"warnings,omitempty"`
	// PrivateMaps is true when the release's source maps are served only to
	// the site's managers (#2784).
	PrivateMaps bool `json:"private_maps,omitempty"`
}

// current is the index when a render of this version wrote it, nil otherwise.
func (i *Index) current() *Index {
	if i == nil || i.Version != indexVersion {
		return nil
	}
	return i
}

func (i *Index) byOutput() map[string]Entry {
	if i == nil || i.Version != indexVersion {
		return nil
	}
	out := make(map[string]Entry, len(i.Entries))
	for _, e := range i.Entries {
		out[e.Output] = e
	}
	return out
}

// SourceOf is the source file an output was rendered from, "" when it is not
// known.
func (i *Index) SourceOf(output string) string { return i.byOutput()[output].Source }

// changes answers whether a file or input differs from the previous render.
type changes struct {
	paths map[string]bool
	data  map[string]bool
	pages bool
}

func newChanges(paths []string) changes {
	c := changes{paths: make(map[string]bool, len(paths)), data: map[string]bool{}}
	for _, p := range paths {
		c.paths[p] = true
		first, rest, _ := strings.Cut(p, "/")
		switch first {
		case dataDir:
			name, _, _ := strings.Cut(rest, "/")
			c.data[name] = true
		case layoutsDir, includesDir:
		default:
			c.pages = c.pages || isTemplated(path.Base(p))
		}
	}
	return c
}

// touches reports whether an input is affected. What import.meta.site reads
// is the release, which every render is a new one of.
func (c changes) touches(input string) bool {
	if input == sitebuild.SiteMetaInput {
		return true
	}
	if input == inputPages {
		return c.pages
	}
	if name, ok := strings.CutPrefix(input, inputData); ok {
		return c.data[name]
	}
	return c.paths[input]
}

// Readers are the outputs that read one of the files at paths, or data in a
// folder one of them is in. A page that only lists the pages of the site
// reads none of them.
func (i *Index) Readers(paths []string) []string {
	if i.current() == nil {
		return nil
	}
	c := newChanges(paths)
	c.pages = false
	var out []string
	for _, e := range i.Entries {
		if slices.ContainsFunc(e.Inputs, func(in string) bool { return in != sitebuild.SiteMetaInput && c.touches(in) }) {
			out = append(out, e.Output)
		}
	}
	return out
}

// Only is the index as if output alone read anything, so a render makes that
// one again, and what is new, and keeps the rest (#3389).
func (i *Index) Only(output string) *Index {
	if i.current() == nil {
		return nil
	}
	out := *i
	out.Entries = slices.Clone(i.Entries)
	for k := range out.Entries {
		if out.Entries[k].Output != output {
			out.Entries[k].Inputs = nil
		}
	}
	return &out
}

// Without is the index with no output that read one of the files at paths, or
// a collection one is in, and the outputs left out: the same outputs a render
// makes again when those files change.
func (i *Index) Without(paths []string) (kept *Index, dropped map[string]bool) {
	c := newChanges(paths)
	out := *i
	out.Entries, dropped = nil, map[string]bool{}
	for _, e := range i.Entries {
		if slices.ContainsFunc(e.Inputs, func(in string) bool { return in != sitebuild.SiteMetaInput && c.touches(in) }) {
			dropped[e.Output] = true
			continue
		}
		out.Entries = append(out.Entries, e)
	}
	return &out, dropped
}

// maxIndexBytes bounds what a stored index may decode to.
const maxIndexBytes = 256 << 20

// DecodeIndex is a stored, gzipped index, nil for one that does not decode:
// a lost record costs a full render, never the publish.
func DecodeIndex(data []byte) *Index {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	index := &Index{}
	if err := json.NewDecoder(io.LimitReader(zr, maxIndexBytes)).Decode(index); err != nil {
		return nil
	}
	return index
}
