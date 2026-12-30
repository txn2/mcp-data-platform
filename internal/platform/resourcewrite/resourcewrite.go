// Package resourcewrite lets something other than a browser write a managed
// resource (#1487).
//
// A managed resource is the only kind of file an asset can reference, and until
// now the only way to put one there was a person at an upload form. That left
// the data half of a referencing asset unrefreshable by the platform itself: an
// agent could rewrite the report on a schedule and could not rewrite the CSV
// the report reads.
//
// This is the same two writes the REST surface makes, against the same store,
// the same blob client and the same version trail, with the same scope
// permission rule applied to the caller's own claims. A revision written here
// is indistinguishable from one uploaded through the portal: same id, same
// canonical URI, same filename, same history, same retention -- which is what
// keeps every citation, prompt attachment and asset reference pointing at it
// resolving across the write.
package resourcewrite

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// The three ways a write does not happen, told apart because each is the
// caller's to act on differently.
var (
	// ErrRefused is a permission decision: the caller may not write where they
	// asked. The message it wraps states what to change.
	ErrRefused = errors.New("managed-resource write refused")
	// ErrNoSuchResource is a replacement naming a file that is not there, or
	// one the caller cannot see. The two are deliberately the same answer: a
	// caller who should not learn the resource exists must not be able to tell
	// them apart.
	//
	// The sentinel itself is the domain package's, so a tool surface can tell
	// an absent file from a failed read without importing this package (#1690).
	ErrNoSuchResource = resource.ErrNoSuchResource
	// ErrUnavailable is the deployment lacking the layer the write needs. It is
	// reported as itself rather than as a failure, so a caller is never told a
	// write happened that could not have.
	ErrUnavailable = errors.New("managed-resource write unavailable")
)

// Writer creates managed resources and replaces their content.
type Writer struct {
	deps resource.Deps
	// registered re-registers the written resource with the MCP server and
	// fires resources/list_changed, so a client holding the old content
	// re-reads it. Without it a replacement is invisible to every client that
	// has already listed.
	registered func(*resource.Resource)
	// unregistered takes a deleted resource out of that same list, keyed on
	// the URI it was registered under.
	unregistered func(uri string)
	trash        Trash
	deletes      DeleteRecorder
}

// DeleteRecorder audits a managed resource deleted and who deleted it, one
// event per file (#3081).
type DeleteRecorder interface {
	RecordDelete(ctx context.Context, res *resource.Resource, by resource.Claims)
	// RecordPurge audits a file in Trash deleted for good.
	RecordPurge(ctx context.Context, res *resource.Resource, by resource.Claims)
}

// Trash keeps a deleted file until its days are up.
type Trash interface {
	Put(ctx context.Context, res *resource.Resource, by resource.Claims) error
	// Erase deletes a file in Trash for good, when by may; there is false when
	// they may not, or Trash has no such file.
	Erase(ctx context.Context, id string, by resource.Claims) (gone *resource.Resource, there bool, err error)
}

// Deps is what a writer is assembled from: the record store, the blob client
// the content lives in, and the callback that tells connected clients the
// resource list moved.
type Deps struct {
	Store       resource.Store
	Blobs       resource.S3Client
	Bucket      string
	URIScheme   string
	MaxVersions int
	Registered  func(*resource.Resource)
	// Unregistered takes a deleted resource out of the MCP resource list,
	// keyed on the URI it was registered under. Nil leaves a deleted file
	// listed until the next reload.
	Unregistered func(uri string)
	// Producers records what wrote each resource (#1569). Nil records nothing.
	Producers producedby.Store
	// Moves records a file refiled (#2946). Nil records nothing.
	Moves resource.MoveRecorder
	// Deletes records each file deleted (#3081). Nil records nothing.
	Deletes DeleteRecorder
	// Trash keeps a file a person deletes (#3349). Nil deletes it for good.
	Trash Trash
	// IndexPolicy decides how a written file is indexed (#2111). Nil applies
	// the built-in rules alone.
	IndexPolicy *indexpolicy.Resolver
	// AdmitRevision judges each new version before it is recorded (#3595). Nil
	// judges none.
	AdmitRevision func(ctx context.Context, res *resource.Resource) error
}

// New builds the writer, or nil when the deployment has no managed-resource
// layer to write into: no record store, or nowhere to put the bytes. A nil
// writer is what a deployment without managed resources has, and the surfaces
// bound to it report that reason rather than accepting a write that goes
// nowhere.
//
// A store with no version trail still yields a writer. Creating does not need
// one -- the trail is recorded when it is there and skipped when it is not,
// exactly as the upload route treats it -- while replacing does, and says so.
func New(d Deps) *Writer {
	if d.Store == nil || d.Blobs == nil {
		return nil
	}
	versions, _ := d.Store.(resource.VersionStore)
	folders, _ := d.Store.(resource.FolderStore)
	return &Writer{
		deps: resource.Deps{
			Store:       d.Store,
			Versions:    versions,
			S3Client:    d.Blobs,
			S3Bucket:    d.Bucket,
			URIScheme:   d.URIScheme,
			MaxVersions: d.MaxVersions,
			Producers:   d.Producers,
			IndexPolicy: d.IndexPolicy, AdmitRevision: d.AdmitRevision,
			Folders: folders, MoveRecorder: d.Moves, DeleteRecorder: d.Deletes, Trash: d.Trash,
		},
		registered:   d.Registered,
		unregistered: d.Unregistered,
		trash:        d.Trash,
		deletes:      d.Deletes,
	}
}

// Create files new content as a managed resource under the caller's identity.
//
// The scope permission is checked before anything is written, and the refusal
// names the scope rather than the file: what the caller has to change is where
// they filed it, not what they filed.
func (w *Writer) Create(
	ctx context.Context, in resource.NewResource, claims resource.Claims,
) (*resource.Resource, error) {
	in.Path = libscope.FilePath(in.Path)
	if !claims.CanWriteFolder(in.Scope, in.ScopeID, in.Path) {
		return nil, fmt.Errorf("you cannot write to %s: %w", FolderPhrase(claims, in.Scope, in.ScopeID, in.Path), ErrRefused)
	}
	res, err := resource.CreateResource(ctx, w.deps, &claims, in)
	if err != nil {
		return nil, fmt.Errorf("could not create the managed resource: %w", err)
	}
	w.notify(res)
	return res, nil
}

// Replace records new content as the resource's next revision. The id, the
// canonical mcp:// URI and the filename are unchanged by contract -- the
// revision path keys the new blob on a fresh per-revision directory and moves
// the head onto it -- so every asset referencing the resource resolves to the
// new bytes without being re-saved.
//
// It returns the version number the content was recorded as, which is what
// makes the write checkable from the version history rather than only from the
// bytes.
func (w *Writer) Replace(
	ctx context.Context, id string, up resource.RevisionUpload, claims resource.Claims,
) (*resource.Resource, int, error) {
	res, err := w.Get(ctx, id, claims)
	if err != nil {
		return nil, 0, err
	}
	if !claims.CanChange(res) {
		return nil, 0, fmt.Errorf("you cannot replace the content of a file in %s: %w",
			ScopePhrase(res.Scope, res.ScopeID), ErrRefused)
	}
	if w.deps.Versions == nil {
		return nil, 0, fmt.Errorf("this deployment keeps no version history for managed resources, "+
			"so content cannot be replaced: %w", ErrUnavailable)
	}

	updated, version, err := resource.ReviseContent(ctx, w.deps, res, &claims, up)
	if err != nil {
		return nil, 0, fmt.Errorf("could not replace the managed resource's content: %w", err)
	}
	w.notify(updated)
	return updated, version.Version, nil
}

// Update writes the metadata half of an edit -- display name, description,
// tags, and how search indexes the file (#2111) -- under the authority to
// change the file, which is the authority a replacement needs.
func (w *Writer) Update(
	ctx context.Context, id string, u resource.Update, claims resource.Claims,
) (*resource.Resource, error) {
	res, err := w.Get(ctx, id, claims)
	if err != nil {
		return nil, err
	}
	if !claims.CanChange(res) {
		return nil, fmt.Errorf("you cannot change a file in %s: %w", ScopePhrase(res.Scope, res.ScopeID), ErrRefused)
	}
	if err := resource.UpdateFields(ctx, w.deps, &claims, res, u); err != nil {
		return nil, fmt.Errorf("could not update the managed resource: %w", err)
	}
	updated, err := w.deps.Store.Get(ctx, res.ID)
	if err != nil {
		return nil, fmt.Errorf("could not read the updated resource: %w", err)
	}
	w.notify(updated)
	return updated, nil
}

// DescribeFolder sets what a folder holds, which its one search entry is
// matched on when its files are not indexed themselves (#2111), under the
// authority to add files to the library. With an empty description it only
// answers whether the folder is there for the caller to change.
func (w *Writer) DescribeFolder(ctx context.Context, addr toolkit.ResourceAddress, description string, claims resource.Claims) error {
	scope, scopeID := resource.ResolveScopeFor(resource.Scope(strings.TrimSpace(addr.Scope)),
		strings.TrimSpace(addr.ScopeID), claims)
	f := resource.NewFolder{Library: resource.ScopeFilter{Scope: scope, ScopeID: scopeID}, Path: addr.Path}
	var err error
	if description == "" {
		err = w.changeableFolder(ctx, f, claims)
	} else {
		err = resource.DescribeFolder(ctx, w.deps, &claims, f, description)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, resource.ErrMoveForbidden):
		return fmt.Errorf("you cannot describe a folder in %s: %w", ScopePhrase(scope, scopeID), ErrRefused)
	case errors.Is(err, resource.ErrFolderEmpty):
		return fmt.Errorf("there is no folder %q in %s: %w", addr.Path, ScopePhrase(scope, scopeID), ErrNoSuchResource)
	default:
		return fmt.Errorf("could not describe the folder: %w", err)
	}
}

// changeableFolder refuses a folder the caller may not write into, and one the
// library does not hold, as describing it would.
func (w *Writer) changeableFolder(ctx context.Context, f resource.NewFolder, claims resource.Claims) error {
	if w.deps.Folders == nil {
		return resource.ErrFoldersUnsupported
	}
	if err := resource.ValidateScope(f.Library.Scope, f.Library.ScopeID); err != nil {
		return err
	}
	if err := resource.ValidatePath(f.Path); err != nil {
		return err
	}
	if !claims.CanWriteFolder(f.Library.Scope, f.Library.ScopeID, f.Path) {
		return resource.ErrMoveForbidden
	}
	held, err := w.deps.Folders.FolderExists(ctx, f.Library, f.Path)
	if err == nil && !held {
		return resource.ErrFolderEmpty
	}
	return err
}

// Get reads a resource the caller may see, so a surface can settle what a
// replacement is about to change before it changes it -- the stored filename a
// replacement must keep, and whether the file is there at all, before a payload
// is decoded.
//
// A resource the caller cannot see reads as absent: those two are deliberately
// one answer, because a caller who should not learn the resource exists must not
// be able to tell them apart. A read that FAILED is a third answer and stays
// one: a scheduled run told its file is gone would stop refreshing it and say
// so in the run log; told the lookup failed, it retries on its next fire.
//
// name is the resource's id, or its address (#3196). Every method of the
// writer that takes one takes either, and acts on the file it finds.
func (w *Writer) Get(ctx context.Context, name string, claims resource.Claims) (*resource.Resource, error) {
	return claims.Find(ctx, w.deps.Store, w.deps.URIScheme, name)
}

func (w *Writer) notify(res *resource.Resource) {
	if w.registered != nil {
		w.registered(res)
	}
}

// FolderPhrase is ScopePhrase for a write into one folder: a Global folder
// names the folders a write grant lets the caller write, or says there are
// none (#2684). A project's folder the caller cannot open reads the same
// whether or not there is such a project (#3567).
func FolderPhrase(claims resource.Claims, scope resource.Scope, scopeID, path string) string {
	if scope == resource.ScopeProject && !resource.CanSeeLibrary(claims, resource.ScopeFilter{Scope: scope, ScopeID: scopeID}) {
		return fmt.Sprintf("project %q: it is not a project you can open. manage_project list gives the ids of the projects you see", scopeID)
	}
	if scope != resource.ScopeGlobal {
		return ScopePhrase(scope, scopeID)
	}
	where := fmt.Sprintf("the global folder %q", path)
	if path == "" {
		where = "the top of the global library"
	}
	if folders := claims.GrantedFolders(); len(folders) > 0 {
		return fmt.Sprintf("%s: in Global you can write only under %s", where, quoteJoin(folders))
	}
	return where + ", which takes administrators and the people an administrator granted write on a folder; you hold no such grant"
}

// quoteJoin is the folders quoted and joined for a sentence.
func quoteJoin(folders []string) string {
	q := make([]string, len(folders))
	for i, f := range folders {
		q[i] = strconv.Quote(f)
	}
	return strings.Join(q, ", ")
}

// ScopePhrase names a scope the way a refusal has to name it: the thing the
// caller must change, in words they can act on, never the id of a record they
// may not be allowed to know exists.
func ScopePhrase(scope resource.Scope, scopeID string) string {
	switch scope {
	case resource.ScopeGlobal:
		return "the global scope, which is administrators only"
	case resource.ScopePersona:
		return fmt.Sprintf("the %q persona scope, which is that persona's administrators only", scopeID)
	case resource.ScopeUser:
		return "another user's scope"
	case resource.ScopeProject:
		return "that project's Resources folder, which its Leads and Members write"
	default:
		return fmt.Sprintf("the %q scope", scope)
	}
}
