package resourcebatch

import (
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Copying and moving several files in one manage_resource call (#3089): the
// files are named as a delete names them (references, or filenames in a
// folder), and each is copied or moved as its own call would be, with its own
// permission check, never decided from the folder or the first entry.

// CheckPath checks the path a call files something under, which may be the top
// level of the library, and says what a path is.
func CheckPath(path string) error {
	if err := libscope.CheckFilePath(libscope.FilePath(path), resource.ValidatePath); err != nil {
		return fmt.Errorf("%w. A path is the folder chain the file is filed under inside the library, "+
			"for example \"datasets\" or \"datasets/media-manager/shows\"; leave it out for the top level", err)
	}
	return nil
}

// Request is how a call names several files.
type Request struct {
	References, Filenames []string
	// Folder is the folder Filenames are in: a path in the library Scope and
	// ScopeID name, or an mcp:// folder address.
	Folder, Scope, ScopeID string
	// Single says the call also names one file with reference or filename.
	Single bool
}

// Several reports whether the call names several files.
func (r Request) Several() bool { return len(r.References) > 0 || len(r.Filenames) > 0 }

// WholeFolder reports whether the call names a folder and no file in it.
func (r Request) WholeFolder() bool {
	return !r.Single && !r.Several() && strings.TrimSpace(r.Folder) != ""
}

// sep separates the folders of a path.
const sep = "/"

// folder is the folder Folder names.
func (r Request) folder() (toolkit.ResourceAddress, error) {
	folder := strings.TrimSpace(r.Folder)
	if !strings.Contains(folder, "://") {
		return toolkit.ResourceAddress{Scope: r.Scope, ScopeID: r.ScopeID, Path: strings.Trim(folder, sep)}, nil
	}
	if !strings.HasSuffix(folder, sep) {
		folder += sep
	}
	parsed, err := resource.ParseURI(refscheme.StoredResourceScheme(), folder)
	if err != nil {
		return toolkit.ResourceAddress{}, fmt.Errorf("folder %q is neither a path nor an mcp:// folder address: %s", r.Folder, err.Error())
	}
	return toolkit.ResourceAddress{Scope: string(parsed.Scope), ScopeID: parsed.ScopeID, Path: strings.Trim(parsed.Path, sep)}, nil
}

// targets checks the list and returns the files and the folder filenames are
// in, or the refusal, which ends saying nothing was done.
func (r Request) targets(limit int, done string) ([]Target, toolkit.ResourceAddress, string) {
	if len(r.Filenames) > 0 && strings.TrimSpace(r.Folder) == "" {
		return nil, toolkit.ResourceAddress{}, "filenames name files in folder: pass folder, the folder they are in, or \"/\" for the top level of the library. Nothing was " + done
	}
	folder, err := r.folder()
	if err != nil {
		return nil, toolkit.ResourceAddress{}, err.Error() + ". Nothing was " + done
	}
	targets, refusal := TargetsFor(r.References, r.Filenames, r.Single, limit, done)
	return targets, folder, refusal
}

// Placed is one file a copy or move put somewhere.
type Placed struct {
	// From is the reference of the file the call named.
	From       string `json:"from"`
	ResourceID string `json:"resource_id"`
	Reference  string `json:"reference"`
	URI        string `json:"uri"`
	Filename   string `json:"filename"`
	// IndexPolicy is how search indexes the file where it is now (#3192).
	IndexPolicy string `json:"index_policy,omitempty"`
	// Version is the version a copy onto a file already there was recorded
	// as (if_exists=replace); absent for a new file and a move.
	Version      int      `json:"version,omitempty"`
	TableChanges []string `json:"table_changes,omitempty"`
}

// Placement is what a copy or a move naming several files reports.
type Placement struct {
	Action    string    `json:"action"`
	Requested int       `json:"requested"`
	Applied   []Placed  `json:"applied"`
	Skipped   []Skipped `json:"skipped"`
	Message   string    `json:"message"`
}

// Writer copies and moves files the caller may change.
type Writer interface {
	Finder
	Copy(ctx context.Context, id string, to toolkit.ResourceCopy, claims resource.Claims) (*resource.Resource, int, error)
	Move(ctx context.Context, id string, to toolkit.ResourceAddress, claims resource.Claims) (*resource.Resource, error)
}

// Placer copies or moves the files a call names, each as its own call would.
type Placer struct {
	Writer   Writer
	ParseRef func(string) (string, error)
	// Tables is what the tables over a file did when it became version.
	Tables func(ctx context.Context, id string, version int) []string
}

// Copy files a copy of each file req names at to, each keeping its own
// display name and description.
func (p Placer) Copy(ctx context.Context, claims resource.Claims, req Request, to toolkit.ResourceCopy) (placement Placement, refusal string) {
	if strings.TrimSpace(to.DisplayName) != "" || strings.TrimSpace(to.Description) != "" {
		return Placement{}, "each file copied keeps its own display_name and description: leave them out when naming several files. Nothing was copied"
	}
	return p.run(ctx, claims, req, placing{action: "copy", done: "copied", verb: "Copied", place: func(res *resource.Resource) (*resource.Resource, int, error) {
		return p.Writer.Copy(ctx, res.ID, to, claims)
	}})
}

// Move moves each file req names to to.
func (p Placer) Move(ctx context.Context, claims resource.Claims, req Request, to toolkit.ResourceAddress) (placement Placement, refusal string) {
	if strings.TrimSpace(to.Path) == "" && strings.TrimSpace(to.Scope) == "" {
		return Placement{}, "name where the files go: a path (\"/\" is the top level of the library), a scope (the library), or both. Nothing was moved"
	}
	return p.run(ctx, claims, req, placing{action: "move", done: "moved", verb: "Moved", place: func(res *resource.Resource) (*resource.Resource, int, error) {
		moved, err := p.Writer.Move(ctx, res.ID, to, claims)
		return moved, 0, err
	}})
}

// placing is what a copy or a move does to each file, and the words its
// answer says it with: action ("copy"), done ("copied") and verb ("Copied").
type placing struct {
	action, done, verb string
	place              func(*resource.Resource) (*resource.Resource, int, error)
}

// run finds each file req names, places it, and reports what was placed and
// what was skipped, or the refusal; a refused call places nothing.
func (p Placer) run(ctx context.Context, claims resource.Claims, req Request, how placing) (placement Placement, refusal string) {
	targets, folder, refusal := req.targets(Max, how.done)
	if refusal != "" {
		return Placement{}, refusal
	}
	lookup := Lookup{Finder: p.Writer, Folder: folder, ParseRef: p.ParseRef}
	out := Placement{Action: how.action, Requested: len(targets), Applied: []Placed{}, Skipped: []Skipped{}}
	for _, target := range targets {
		res, reason := lookup.Find(ctx, claims, target)
		if res == nil {
			out.Skipped = append(out.Skipped, Skipped{Reference: target.Reference, Filename: target.Filename, Reason: reason})
			continue
		}
		placed, version, err := how.place(res)
		if err != nil {
			out.Skipped = append(out.Skipped, Skipped{Reference: target.Reference, Filename: target.Filename, Reason: err.Error()})
			continue
		}
		out.Applied = append(out.Applied, p.report(ctx, res, placed, version))
	}
	out.Message = Done(how.verb, out.Requested, len(out.Applied), len(out.Skipped))
	return out, ""
}

// report is one file placed.
func (p Placer) report(ctx context.Context, from, placed *resource.Resource, version int) Placed {
	out := Placed{
		From: refscheme.Resource + from.ID, ResourceID: placed.ID, Reference: refscheme.Resource + placed.ID,
		URI: placed.URI, Filename: placed.Filename, IndexPolicy: placed.IndexPolicy,
	}
	if version > 1 {
		out.Version = version
		out.TableChanges = p.Tables(ctx, placed.ID, version)
	}
	return out
}
