// Package resourcebatch is the part of a manage_resource delete naming several
// files (#3081) that is not the delete itself: checking the list, finding the
// file each entry names among those the caller can see, and saying what the
// call did. The tool deletes each file found as its own call would.
package resourcebatch

import (
	"context"
	"fmt"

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
	return TargetsFor(references, filenames, single, Max, "deleted")
}

// TargetsFor is Targets for a call that does something else to its files
// (#3089): at most limit of them, and done is what the refusal says was not
// done to any ("copied", "moved").
func TargetsFor(references, filenames []string, single bool, limit int, done string) (targets []Target, refusal string) {
	refs, names := assetbulk.Distinct(references), assetbulk.Distinct(filenames)
	nothing := ". Nothing was " + done
	switch {
	case len(refs) > 0 && len(names) > 0:
		return nil, "name the files with references, or with filenames in one folder, not both" + nothing
	case single:
		return nil, "name one file with reference or filename, or several with references or filenames, not both" + nothing
	case len(refs)+len(names) == 0:
		return nil, "references and filenames are empty: name the files" + nothing
	case len(references)+len(filenames) > limit:
		return nil, fmt.Sprintf("at most %d files per call; this one names %d", limit, len(references)+len(filenames)) + nothing
	}
	// The call names its files one way only, so one of the two is empty.
	if len(names) > 0 {
		targets = make([]Target, 0, len(names))
		for _, n := range names {
			targets = append(targets, Target{Filename: n})
		}
		return targets, ""
	}
	targets = make([]Target, 0, len(refs))
	for _, r := range refs {
		targets = append(targets, Target{Reference: r})
	}
	return targets, ""
}

// Skipped is a file the call named that it did not act on, named as the call
// named it.
type Skipped struct {
	Reference string `json:"reference,omitempty"`
	Filename  string `json:"filename,omitempty"`
	Reason    string `json:"reason"`
}

// Finder is how a file is found among those the caller can see: by its id or
// its address, and in a folder by filename. Each answers nothing, or an error,
// for a file the caller cannot see.
type Finder interface {
	Get(ctx context.Context, name string, claims resource.Claims) (*resource.Resource, error)
	Locate(ctx context.Context, addr toolkit.ResourceAddress, claims resource.Claims) (*resource.Resource, string, error)
}

// Lookup is where a call's files are found: among those Finder lets the
// caller see, a filename in Folder (the call's library and folder), and a
// reference or an address, read by ParseRef as the tool reads it.
type Lookup struct {
	Finder   Finder
	Folder   toolkit.ResourceAddress
	ParseRef func(string) (string, error)
}

// Find is the file target names and the caller can see, or why there is
// none. A file the caller cannot see reads as one that is not there.
func (l Lookup) Find(ctx context.Context, claims resource.Claims, target Target) (res *resource.Resource, reason string) {
	if target.Reference != "" {
		return l.byReference(ctx, claims, target.Reference)
	}
	address := l.Folder
	address.Filename = target.Filename
	res, _, err := l.Finder.Locate(ctx, address, claims)
	if err != nil || res == nil {
		return nil, NotVisible
	}
	return res, ""
}

// byReference is the file an mcp:resource:<id> reference or an mcp:// address
// names and the caller can see, or why there is none.
func (l Lookup) byReference(ctx context.Context, claims resource.Claims, reference string) (res *resource.Resource, reason string) {
	name, err := l.ParseRef(reference)
	if err != nil {
		return nil, err.Error()
	}
	if res, err := l.Finder.Get(ctx, name, claims); err == nil && res != nil {
		return res, ""
	}
	return nil, NotVisible
}

// Done says what a copy or a move naming several files did: verb is
// "Copied" or "Moved".
func Done(verb string, requested, applied, skipped int) string {
	msg := fmt.Sprintf("%s %d of %d files, each as its own call would be.", verb, applied, requested)
	msg += skippedNote(skipped)
	return msg
}

func skippedNote(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" %d skipped; each skipped file says why.", n)
}

// Message says what a delete naming several files did.
func Message(fate Fate, requested, deleted, skipped, forced int) string {
	msg := fmt.Sprintf("Deleted %d of %d files.", deleted, requested)
	if deleted > 0 {
		msg += " " + fate.Says(RestoreFile, "their references")
	}
	msg += skippedNote(skipped)
	if forced > 0 {
		msg += fmt.Sprintf(" %d were forced past what still pointed at them; each lists what now points at a file that is not there.", forced)
	}
	return msg
}
