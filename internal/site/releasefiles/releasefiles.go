// Package releasefiles puts the files of a release together: it checks the
// files a publish was handed, and lays them over the release it starts from.
package releasefiles

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitefs"
	"github.com/txn2/mcp-data-platform/internal/site/sitepath"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
)

// Input is one file a publish was handed.
type Input struct {
	Path string
	Body []byte
	// Sum is Body's digest, set when the file is taken into a release, and
	// StoredIn the prefix it is stored under (site.File.StoredIn).
	Sum, StoredIn string
}

// Request is the files of one publish. With Overlay they are laid over the
// basis, without the ones in Remove.
type Request struct {
	Files   []Input
	Remove  []string
	Overlay bool
}

// Built is a publish's files read and checked, before any is stored.
type Built struct {
	// Inputs is what has to be written, Kept what comes from the base as it is.
	Inputs  []Input
	Kept    []site.File
	Removed []string
	// Data is what the release's data files declare: the redirect map, the
	// headers and the application contract (site.IsDataFile).
	Data  site.Release
	total int64
}

// Basis is the release a publish starts from: the one it overlays, or the one
// the environment serves, whose files need not be written again.
type Basis struct {
	Release *site.Release
	// Files is what an edit starts from: the release's source when it has one,
	// and otherwise the files it serves.
	Files  []site.File
	ByPath map[string]site.File
	// ByDigest holds only files kept by digest: a file under a release's own
	// prefix is stored at its path, so it cannot stand in for another path.
	ByDigest map[string]site.File
	// Output is what the release serves, and Index what each output read.
	Output []site.File
	Index  *siterender.Index
}

// NewBasis is a basis of a release and the files it serves.
func NewBasis(rel *site.Release, files []site.File) *Basis {
	b := &Basis{Release: rel, Files: files, Output: files, ByPath: make(map[string]site.File, len(files)), ByDigest: make(map[string]site.File, len(files))}
	for _, f := range files {
		b.ByPath[f.Path] = f
		b.NoteDigest(f)
	}
	return b
}

// NoteDigest remembers a file kept by digest.
func (b *Basis) NoteDigest(f site.File) {
	if f.StoredIn == "" {
		b.ByDigest[f.SHA256] = f
	}
}

// Reusable is the stored file that already holds in's bytes under the type in
// is served as, so nothing has to be compressed or written.
func (b *Basis) Reusable(in Input, contentType string) (site.File, bool) {
	if f, ok := b.ByPath[in.Path]; ok && f.SHA256 == in.Sum && f.ContentType == contentType {
		return f, true
	}
	if f, ok := b.ByDigest[in.Sum]; ok && f.ContentType == contentType {
		f.Path = in.Path
		return f, true
	}
	return site.File{}, false
}

// Prepare checks a publish's files against the limits and pulls out the
// redirect map. An overlay starts from the base's files and redirects.
func Prepare(req Request, base *Basis, limits siteconfig.Config) (*Built, error) {
	b := &Built{Data: site.Release{Redirects: []site.Redirect{}, Headers: []site.HeaderRule{}}}
	if req.Overlay {
		b.Data.Redirects, b.Data.Headers, b.Data.Contract = base.Release.Redirects, base.Release.Headers, base.Release.Contract
	}
	seen := make(map[string]bool, len(req.Files))
	for _, f := range req.Files {
		if sitepath.IsJunk(f.Path) {
			continue
		}
		if err := b.add(f, seen, limits); err != nil {
			return nil, err
		}
	}
	if req.Overlay {
		if err := b.overlay(base, req.Remove, seen); err != nil {
			return nil, err
		}
	} else if len(req.Remove) > 0 {
		return nil, refused("a file can only be deleted from a base: name the release with base")
	}
	if err := b.checkTotals(limits); err != nil {
		return nil, err
	}
	return b, nil
}

// overlay fills in what the publish leaves alone: the base's files it neither
// replaces nor removes, and the ones it sends back unchanged.
func (b *Built) overlay(base *Basis, remove []string, seen map[string]bool) error {
	gone, err := b.takeRemovals(base, remove, seen)
	if err != nil {
		return err
	}
	changed := b.Inputs[:0]
	for _, in := range b.Inputs {
		if f, ok := base.ByPath[in.Path]; ok && f.SHA256 == in.Sum {
			b.Kept = append(b.Kept, f)
			continue
		}
		changed = append(changed, in)
	}
	b.Inputs = changed
	for _, f := range base.Files {
		if !seen[f.Path] && !gone[f.Path] {
			b.Kept = append(b.Kept, f)
			b.total += f.Size
		}
	}
	return nil
}

// takeRemovals checks the paths a publish removes from its base and records
// them; deleting a data file declares nothing in it.
func (b *Built) takeRemovals(base *Basis, remove []string, seen map[string]bool) (map[string]bool, error) {
	gone := make(map[string]bool, len(remove))
	for _, p := range remove {
		name, err := sitepath.CleanPath(p)
		if err != nil {
			return nil, &RefusedError{Msg: err.Error()}
		}
		if seen[name] {
			return nil, refused("file %q is both sent and deleted", name)
		}
		if site.IsDataFile(name) {
			_ = b.Data.SetDataFile(name, "") // declaring nothing does not fail
			continue
		}
		if _, ok := base.ByPath[name]; !ok {
			return nil, refused("there is no file %q to delete in release %d", name, base.Release.Number)
		}
		gone[name] = true
		b.Removed = append(b.Removed, name)
	}
	slices.Sort(b.Removed)
	return gone, nil
}

// Unchanged reports an overlay that would make a release identical to its base.
func (b *Built) Unchanged(base *Basis) bool {
	return base.Release != nil && len(b.Inputs) == 0 && len(b.Removed) == 0 && b.Data.SameData(base.Release)
}

// add takes one file into the release, or a data file's declaration.
func (b *Built) add(f Input, seen map[string]bool, limits siteconfig.Config) error {
	name, err := sitepath.CleanPath(f.Path)
	if err != nil {
		return &RefusedError{Msg: err.Error()}
	}
	if seen[name] {
		return refused("file %q appears twice", name)
	}
	seen[name] = true
	if site.IsDataFile(name) {
		if err := b.Data.SetDataFile(name, string(f.Body)); err != nil {
			return &RefusedError{Msg: err.Error()}
		}
		return nil
	}
	if int64(len(f.Body)) > limits.MaxFileBytes {
		return refused("file %q is %d bytes, more than the %d sites.max_file_bytes allows", name, len(f.Body), limits.MaxFileBytes)
	}
	b.total += int64(len(f.Body))
	sum := sha256.Sum256(f.Body)
	b.Inputs = append(b.Inputs, Input{Path: name, Body: f.Body, Sum: hex.EncodeToString(sum[:])})
	return nil
}

// checkTotals refuses a release with no files, or more than the limits hold.
func (b *Built) checkTotals(limits siteconfig.Config) error {
	count := len(b.Inputs) + len(b.Kept)
	switch {
	case count == 0:
		return refused("the publish holds no files to serve")
	case count > limits.MaxFiles:
		return refused("the publish holds %d files, more than the %d sites.max_release_files allows", count, limits.MaxFiles)
	case b.total > limits.MaxReleaseBytes:
		return refused("the publish holds %d bytes, more than the %d sites.max_release_bytes allows", b.total, limits.MaxReleaseBytes)
	}
	return nil
}

// Source is the source tree a dry run renders, its new files not stored.
func (b *Built) Source() []site.File {
	whole := slices.Clone(b.Kept)
	for _, in := range b.Inputs {
		whole = append(whole, site.File{Path: in.Path, SHA256: in.Sum, ContentType: site.ServedType(in.Path), Size: int64(len(in.Body))})
	}
	return whole
}

// RefusedError is a command refused for a reason the caller can act on. Err,
// when set, is the error it stands for, read by identity.
type RefusedError struct {
	Msg string
	Err error
}

func (e *RefusedError) Error() string { return e.Msg }

// Unwrap is the error the refusal stands for, nil for none.
func (e *RefusedError) Unwrap() error { return e.Err }

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Tree is a release's files as a file system: the pending ones from memory, and
// the others from read when they are opened.
func Tree(files []site.File, pending []Input, read func(site.File) ([]byte, error)) fs.FS {
	bodies := make(map[string][]byte, len(pending))
	for _, in := range pending {
		bodies[in.Path] = in.Body
	}
	entries, byPath := make([]sitefs.Entry, 0, len(files)), make(map[string]site.File, len(files))
	for _, f := range files {
		entries = append(entries, sitefs.Entry{Path: f.Path, Size: f.Size})
		byPath[f.Path] = f
	}
	return sitefs.New(entries, func(name string) ([]byte, error) {
		if body, ok := bodies[name]; ok {
			return slices.Clone(body), nil
		}
		return read(byPath[name])
	})
}
