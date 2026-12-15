// Package resourcebatch is the part of a manage_resource delete naming several
// files (#3081) that is not the delete itself: checking the list, finding the
// file each entry names among those the caller can see, and saying what the
// call did. The tool deletes each file found as its own call would.
package resourcebatch

import (
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/portal/assetbulk"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Max is the most files one delete names, as many as a manage_asset call
// names with asset_ids.
const Max = assetbulk.MaxAssets

// NotVisible is the one reason a file the caller cannot see, or that is not
// there, is skipped for, so a skip never tells which of the two it was.
const NotVisible = "there is no managed resource by that name that you can see"

// Target is one file a delete names: by reference (an mcp:resource:<id>
// reference or an mcp:// address) or by filename in the call's folder.
type Target struct {
	Reference, Filename string
}

// Targets checks a delete naming several files and returns the files it
// names, or the refusal; a refused call deletes nothing. single says the call
// also names one file with reference or filename.
func Targets(references, filenames []string, single bool) (targets []Target, refusal string) {
	refs, names := assetbulk.Distinct(references), assetbulk.Distinct(filenames)
	switch {
	case len(refs) > 0 && len(names) > 0:
		return nil, "name the files with references, or with filenames in one folder, not both. Nothing was deleted"
	case single:
		return nil, "name one file with reference or filename, or several with references or filenames, not both. Nothing was deleted"
	case len(refs)+len(names) == 0:
		return nil, "references and filenames are empty: name the files to delete. Nothing was deleted"
	case len(references)+len(filenames) > Max:
		return nil, fmt.Sprintf("at most %d files per call; this one names %d. Nothing was deleted", Max, len(references)+len(filenames))
	}
	targets = make([]Target, 0, Max)
	for _, r := range refs {
		targets = append(targets, Target{Reference: r})
	}
	for _, n := range names {
		targets = append(targets, Target{Filename: n})
	}
	return targets, ""
}

// Finder is how a file is found among those the caller can see: by id, and
// at an address. Each answers nothing, or an error, for a file the caller
// cannot see.
type Finder interface {
	Get(ctx context.Context, id string, claims resource.Claims) (*resource.Resource, error)
	Locate(ctx context.Context, addr toolkit.ResourceAddress, claims resource.Claims) (*resource.Resource, string, error)
}

// Lookup is where a call's files are found: among those Finder lets the
// caller see, a filename in Folder (the call's library and folder), and an
// mcp:resource:<id> reference read by ParseRef as the tool reads it.
type Lookup struct {
	Finder   Finder
	Folder   toolkit.ResourceAddress
	ParseRef func(string) (string, error)
}

// Find is the file target names and the caller can see, or why there is
// none. A file the caller cannot see reads as one that is not there.
func (l Lookup) Find(ctx context.Context, claims resource.Claims, target Target) (res *resource.Resource, reason string) {
	if target.Reference != "" && !strings.Contains(target.Reference, "://") {
		return l.byID(ctx, claims, target.Reference)
	}
	address := l.Folder
	address.Filename = target.Filename
	if target.Reference != "" {
		parsed, ok := AddressOfURI(target.Reference)
		if !ok {
			return nil, fmt.Sprintf("%q is neither an mcp:resource:<id> reference nor an mcp:// address this platform issues", target.Reference)
		}
		address = parsed
	}
	res, _, err := l.Finder.Locate(ctx, address, claims)
	if err != nil || res == nil {
		return nil, NotVisible
	}
	return res, ""
}

// byID is the file an mcp:resource:<id> reference names and the caller can
// see, or why there is none.
func (l Lookup) byID(ctx context.Context, claims resource.Claims, reference string) (res *resource.Resource, reason string) {
	id, err := l.ParseRef(reference)
	if err != nil {
		return nil, err.Error()
	}
	if res, err := l.Finder.Get(ctx, id, claims); err == nil && res != nil {
		return res, ""
	}
	return nil, NotVisible
}

// AddressOfURI is the address an mcp:// URI names: its library, folder and
// filename.
func AddressOfURI(uri string) (toolkit.ResourceAddress, bool) {
	parsed, err := resource.ParseURI("", uri)
	if err != nil {
		return toolkit.ResourceAddress{}, false
	}
	folder, filename := "", parsed.Path
	if i := strings.LastIndex(parsed.Path, "/"); i >= 0 {
		folder, filename = parsed.Path[:i], parsed.Path[i+1:]
	}
	return toolkit.ResourceAddress{Scope: string(parsed.Scope), ScopeID: parsed.ScopeID, Path: folder, Filename: filename}, filename != ""
}

// Message says what a delete naming several files did.
func Message(requested, deleted, skipped, forced int) string {
	msg := fmt.Sprintf("Deleted %d of %d files, each with its version history.", deleted, requested)
	if skipped > 0 {
		msg += fmt.Sprintf(" %d skipped; each skipped file says why.", skipped)
	}
	if forced > 0 {
		msg += fmt.Sprintf(" %d were forced past what still pointed at them; each lists what now points at a file that is not there.", forced)
	}
	return msg
}
