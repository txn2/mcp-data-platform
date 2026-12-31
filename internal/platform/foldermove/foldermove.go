// Package foldermove moves a folder of managed resources, with everything in
// it, to another path or another library (#1529, #3570).
//
// A move is planned before anything is written: the files and what they weigh,
// the names already taken at the other end, the sites that serve any of it,
// and who can open it now and after. The plan is what a dry run answers and
// what a refusal carries. The write is one transaction (the resource store's
// MoveFolderTree), so a folder is never part moved, and every address a file
// leaves keeps answering for the people who may read the file where it is.
package foldermove

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// MaxFiles is the most files one move carries. More is refused, never cut
// short.
const MaxFiles = 20000

// maxNamed is the most conflicts an answer names, and the most folders the
// refusal of a folder that is too large does; the count is of all of them.
const maxNamed = 20

// auditWriters is how many of the files' audit events are written at once.
const auditWriters = 4

// Place is a folder: a library and a path in it.
type Place struct {
	Library resource.ScopeFilter
	Path    string
}

// Request is one move asked for.
type Request struct {
	From, To Place
	// DryRun answers the plan and moves nothing.
	DryRun bool
	// Confirm is the plan's own confirm value, passed back to move a folder a
	// site serves. It names the sites it was given for, so one that mounts the
	// folder later is asked about again.
	Confirm string
	// Upkeep is the platform moving its own folders (a mailbox source's
	// attachments): the sites are not asked about.
	Upkeep bool
}

// crosses reports whether the move changes libraries.
func (r Request) crosses() bool { return r.From.Library != r.To.Library }

// Reader is what planning a move asks of the resource store.
type Reader interface {
	FolderLevel(ctx context.Context, filter resource.Filter, parent string) ([]resource.Folder, error)
	FilesUnder(ctx context.Context, lib resource.ScopeFilter, path string, limit int) ([]resource.Resource, error)
	FiledAt(ctx context.Context, uris []string) ([]resource.Resource, error)
	FoldersUnder(ctx context.Context, lib resource.ScopeFilter, path string) (int, error)
	SitesMounting(ctx context.Context, lib resource.ScopeFilter, path string) ([]string, error)
}

// SiteNames is the names of the sites of ids the caller can open, and how many
// of the rest there are.
type SiteNames func(ctx context.Context, claims *resource.Claims, ids []string) (names []string, others int, err error)

// Mover moves folders for one surface.
type Mover struct {
	Deps resource.Deps
	// Sites names the sites a move affects. Nil counts them.
	Sites SiteNames
}

// Move plans req and, unless it is a dry run, carries it out. Every refusal
// leaves both libraries as they were.
//
// The caller must be able to take every file out of where it is and to write
// where it goes, checked for the whole folder before the first row changes: a
// folder is not a thing with permissions of its own, so the authority to move
// it is the authority over what is in it.
func (m Mover) Move(ctx context.Context, claims *resource.Claims, req Request) (*Answer, error) {
	reader, ok := m.Deps.Store.(Reader)
	if !ok || m.Deps.Folders == nil {
		return nil, refuseAs(http.StatusServiceUnavailable, resource.ErrFoldersUnsupported)
	}
	if err := check(ctx, claims, req); err != nil {
		return nil, err
	}
	files, err := m.contents(ctx, reader, claims, req)
	if err != nil {
		return nil, err
	}
	moves, err := m.relocations(req, files)
	if err != nil {
		return nil, err
	}
	j := job{Mover: m, reader: reader, claims: claims, req: req, files: files, moves: moves}
	plan, err := j.plan(ctx)
	if err != nil || req.DryRun {
		return plan, err
	}
	if err := allowed(req, plan); err != nil {
		return nil, err
	}
	return plan, j.carry(ctx, plan)
}

// job is one move being planned and carried out: what was asked, by whom, and
// the files with where each goes.
type job struct {
	Mover
	reader Reader
	claims *resource.Claims
	req    Request
	files  []resource.Resource
	moves  []resource.Move
}

// valid refuses a place no library has.
func (p Place) valid() error {
	if err := resource.ValidateScope(p.Library.Scope, p.Library.ScopeID); err != nil {
		return err
	}
	return resource.ValidatePath(p.Path)
}

// check refuses what no folder could be moved by, and a caller with no
// authority over either end.
func check(ctx context.Context, claims *resource.Claims, req Request) error {
	for _, at := range []Place{req.From, req.To} {
		if err := at.valid(); err != nil {
			return refuseAs(http.StatusBadRequest, err)
		}
	}
	if !req.crosses() && req.From.Path == req.To.Path {
		return refuse(http.StatusConflict, nil, "%q is already where it is", req.From.Path)
	}
	// A folder inside itself has no result: every file in it would be under
	// its own new place.
	if !req.crosses() && resource.PathUnder(req.To.Path, req.From.Path) {
		return refuse(http.StatusConflict, nil, "%q is inside %q and cannot hold it", req.To.Path, req.From.Path)
	}
	if err := authority(claims, req); err != nil {
		return err
	}
	if req.crosses() {
		if err := libscope.CheckExists(ctx, string(req.To.Library.Scope), req.To.Library.ScopeID); err != nil {
			return refuseAs(http.StatusBadRequest, err)
		}
	}
	return nil
}

// authority refuses a caller who may not change both ends: the folder leaves
// the folder holding it and joins another. A library they cannot open is
// refused the same way, whatever it holds.
func authority(claims *resource.Claims, req Request) error {
	if !resource.CanSeeLibrary(*claims, req.From.Library) ||
		!claims.CanWriteFolder(req.From.Library.Scope, req.From.Library.ScopeID, resource.ParentFolder(req.From.Path)) {
		return refuse(http.StatusForbidden, resource.ErrMoveForbidden,
			"you cannot move folders out of that library: it takes the right to change what is in it")
	}
	if !claims.CanWriteFolder(req.To.Library.Scope, req.To.Library.ScopeID, resource.ParentFolder(req.To.Path)) {
		return refuseAs(http.StatusForbidden, resource.ErrMoveForbidden)
	}
	return nil
}

// contents reads the folder's files, refusing one that is not there and one
// holding more than a move carries.
func (m Mover) contents(ctx context.Context, reader Reader, claims *resource.Claims, req Request) ([]resource.Resource, error) {
	if err := m.fits(ctx, reader, req.From); err != nil {
		return nil, err
	}
	// A file added since it was counted refuses the move when it is written.
	files, err := reader.FilesUnder(ctx, req.From.Library, req.From.Path, MaxFiles)
	if err != nil {
		return nil, fmt.Errorf("reading the folder: %w", err)
	}
	if len(files) == 0 {
		// An empty folder moves when it is stored (#1872).
		stored, err := m.Deps.Folders.FolderExists(ctx, req.From.Library, req.From.Path)
		if err != nil {
			return nil, fmt.Errorf("reading the folder: %w", err)
		}
		if !stored {
			return nil, refuseAs(http.StatusNotFound, resource.ErrFolderEmpty)
		}
	}
	for i := range files {
		if !resource.CanModifyResource(*claims, &files[i]) {
			return nil, refuse(http.StatusForbidden, resource.ErrMoveForbidden,
				"%q is under %q and you may not change it; nothing was moved", files[i].DisplayName, req.From.Path)
		}
	}
	return files, nil
}

// relocations is where each file goes, refusing a path the library cannot hold
// and two files that would land on one address.
func (m Mover) relocations(req Request, files []resource.Resource) ([]resource.Move, error) {
	scheme := m.Deps.URIScheme
	if scheme == "" {
		scheme = resource.DefaultURIScheme
	}
	to := req.To.Library
	moves, taken := make([]resource.Move, 0, len(files)), make(map[string]string, len(files))
	for i := range files {
		f := &files[i]
		path := resource.RepointPath(f.Path, req.From.Path, req.To.Path)
		if err := resource.ValidatePath(path); err != nil {
			return nil, refuseAs(http.StatusBadRequest, err)
		}
		uri := resource.RelocatedURI(scheme, f, to.Scope, to.ScopeID, path)
		if other, dup := taken[uri]; dup {
			return nil, refuse(http.StatusConflict, nil,
				"%q and %q would both answer at %s; nothing was moved", other, f.DisplayName, uri)
		}
		taken[uri] = f.DisplayName
		moves = append(moves, resource.Move{
			ID: f.ID, Scope: to.Scope, ScopeID: to.ScopeID, Path: path, URI: uri, FromURI: f.URI,
			From: resource.From{Library: req.From.Library, Path: f.Path, IndexPolicy: f.IndexPolicy},
		})
	}
	return moves, nil
}

// plan is what the move would do, for the caller to read before it is done.
func (j job) plan(ctx context.Context) (*Answer, error) {
	req := j.req
	out := &Answer{
		Scope: req.From.Library.Scope, ScopeID: req.From.Library.ScopeID, From: req.From.Path,
		ToScope: req.To.Library.Scope, ToScopeID: req.To.Library.ScopeID, To: req.To.Path,
		DryRun: req.DryRun, Files: len(j.files), Moved: []Entry{},
	}
	for i := range j.files {
		out.SizeBytes += j.files[i].SizeBytes
	}
	var err error
	if out.Folders, err = j.reader.FoldersUnder(ctx, req.From.Library, req.From.Path); err != nil {
		return nil, fmt.Errorf("counting the folders: %w", err)
	}
	if err := j.conflicts(ctx, out); err != nil {
		return nil, err
	}
	if req.Upkeep {
		return out, nil
	}
	return out, j.audience(ctx, j.reader, j.claims, req, out)
}

// conflicts fills the names already taken where the folder would go: the
// files, and, in another library, the folder itself. Folders of two libraries
// are never merged.
func (j job) conflicts(ctx context.Context, out *Answer) error {
	out.Conflicts = []Conflict{}
	moving, uris := make(map[string]bool, len(j.moves)), make([]string, 0, len(j.moves))
	for _, mv := range j.moves {
		moving[mv.ID] = true
		uris = append(uris, mv.URI)
	}
	taken, err := j.reader.FiledAt(ctx, uris)
	if err != nil {
		return fmt.Errorf("checking the target folder: %w", err)
	}
	for i := range taken {
		if !moving[taken[i].ID] {
			out.conflict(j.claims, &taken[i])
		}
	}
	if out.ConflictCount > 0 || !j.req.crosses() {
		return nil
	}
	there, err := folderThere(ctx, j.reader, j.req.To)
	if err != nil || !there {
		return err
	}
	out.ConflictCount = 1
	out.Conflicts = append(out.Conflicts, Conflict{URI: address(j.Deps.URIScheme, j.req.To), Name: "the folder " + j.req.To.Path})
	return nil
}

// conflict counts a file in the way, listed while the list has room and named
// only to a caller who can open it.
func (p *Answer) conflict(claims *resource.Claims, held *resource.Resource) {
	p.ConflictCount++
	if len(p.Conflicts) == maxNamed {
		return
	}
	c := Conflict{URI: held.URI}
	if resource.CanAccessResource(*claims, held) {
		c.Name = held.DisplayName
	}
	p.Conflicts = append(p.Conflicts, c)
}

// folderThere reports whether a library already has a folder at a path.
func folderThere(ctx context.Context, reader Reader, at Place) (bool, error) {
	stored, err := reader.FoldersUnder(ctx, at.Library, at.Path)
	if err != nil {
		return false, fmt.Errorf("checking the target folder: %w", err)
	}
	if stored > 0 {
		return true, nil
	}
	files, err := reader.FilesUnder(ctx, at.Library, at.Path, 1)
	if err != nil {
		return false, fmt.Errorf("checking the target folder: %w", err)
	}
	return len(files) > 0, nil
}

// address is a folder's mcp:// address, ending in a slash.
func address(scheme string, at Place) string {
	if scheme == "" {
		scheme = resource.DefaultURIScheme
	}
	return strings.TrimSuffix(resource.BuildURI(scheme, at.Library.Scope, at.Library.ScopeID, at.Path, "x"), "x")
}

// audience fills the sites the move affects and who can open the files.
func (m Mover) audience(ctx context.Context, reader Reader, claims *resource.Claims, req Request, out *Answer) error {
	ids, err := reader.SitesMounting(ctx, req.From.Library, req.From.Path)
	if err != nil {
		return fmt.Errorf("checking the sites that serve the folder: %w", err)
	}
	if out.Sites, err = m.named(ctx, claims, ids); err != nil {
		return err
	}
	if len(ids) > 0 {
		out.Confirm = confirmation(req, ids)
	}
	after, err := reader.SitesMounting(ctx, req.To.Library, req.To.Path)
	if err != nil {
		return fmt.Errorf("checking the sites that serve the target folder: %w", err)
	}
	if out.SitesAfter, err = m.named(ctx, claims, after); err != nil {
		return err
	}
	out.ReadersNow = Readers(*claims, req.From.Library, out.Sites)
	out.ReadersAfter = Readers(*claims, req.To.Library, out.SitesAfter)
	return nil
}

// named splits sites into the ones the caller can open, by name, and a count
// of the rest.
func (m Mover) named(ctx context.Context, claims *resource.Claims, ids []string) (Sites, error) {
	if len(ids) == 0 || m.Sites == nil {
		return Sites{Names: []string{}, Others: len(ids)}, nil
	}
	names, others, err := m.Sites(ctx, claims, ids)
	if err != nil {
		return Sites{}, fmt.Errorf("naming the sites that serve the folder: %w", err)
	}
	if names == nil {
		names = []string{}
	}
	return Sites{Names: names, Others: others}, nil
}

// confirmation is the value that confirms one move past the sites ids.
func confirmation(req Request, ids []string) string {
	parts := append([]string{
		string(req.From.Library.Scope), req.From.Library.ScopeID, req.From.Path,
		string(req.To.Library.Scope), req.To.Library.ScopeID, req.To.Path,
	}, ids...)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// allowed refuses a plan that cannot be carried out: a name taken, or a site
// serving the folder that the caller has not confirmed.
func allowed(req Request, plan *Answer) error {
	if plan.ConflictCount > 0 {
		r := refuse(http.StatusConflict, nil, "%s", ConflictWords(plan))
		r.Plan = plan
		return r
	}
	if plan.Confirm != "" && req.Confirm != plan.Confirm {
		r := refuse(http.StatusConflict, nil, "%s", SiteWords(plan))
		r.Plan = plan
		return r
	}
	return nil
}

// carry writes the move, then tells what lists files and what audits them.
func (j job) carry(ctx context.Context, plan *Answer) error {
	req, moves := j.req, j.moves
	tree := resource.FolderRename{Library: req.From.Library, From: req.From.Path, To: req.To.Path}
	if req.crosses() {
		tree.ToLibrary = req.To.Library
	}
	err := j.Deps.Folders.MoveFolderTree(ctx, tree, moves)
	switch {
	case errors.Is(err, resource.ErrURIConflict):
		return refuse(http.StatusConflict, err, "another resource already answers at an address under %q; nothing was moved", req.To.Path)
	case errors.Is(err, resource.ErrFolderChanged):
		return refuse(http.StatusConflict, err, "%s", resource.ErrFolderChanged.Error())
	case err != nil:
		return fmt.Errorf("moving the folder: %w", err)
	}
	for i, mv := range moves {
		plan.Moved = append(plan.Moved, Entry{ID: mv.ID, Path: mv.Path, URI: mv.URI, FromURI: mv.FromURI})
		j.announce(j.files[i], mv)
	}
	j.record(ctx, j.claims, req, j.files, moves)
	return nil
}

// announce takes a file out of the MCP resource list at the address it left
// and puts it in at the one it has.
func (m Mover) announce(was resource.Resource, mv resource.Move) {
	if m.Deps.OnDelete != nil {
		m.Deps.OnDelete(mv.FromURI)
	}
	if m.Deps.OnCreate != nil {
		was.Scope, was.ScopeID, was.Path, was.URI = mv.Scope, mv.ScopeID, mv.Path, mv.URI
		m.Deps.OnCreate(&was)
	}
}

// folderRecorder audits a whole folder's move in one event.
type folderRecorder interface {
	RecordFolderMove(ctx context.Context, ev resource.FolderMoveEvent)
}

// record audits the folder, then each file. The move is done whatever becomes
// of its records.
func (m Mover) record(ctx context.Context, claims *resource.Claims, req Request, files []resource.Resource, moves []resource.Move) {
	if m.Deps.MoveRecorder == nil {
		return
	}
	who := resource.PersonAddress(*claims)
	if rec, ok := m.Deps.MoveRecorder.(folderRecorder); ok {
		rec.RecordFolderMove(ctx, resource.FolderMoveEvent{
			From: req.From.Library, To: req.To.Library, FromPath: req.From.Path, ToPath: req.To.Path,
			Files: len(files), UserID: claims.Sub, UserEmail: who,
		})
	}
	var g errgroup.Group
	g.SetLimit(auditWriters)
	for i := range moves {
		mv, name := moves[i], files[i].DisplayName
		g.Go(func() error {
			m.Deps.MoveRecorder.RecordMove(ctx, resource.MoveEvent{
				ResourceID: mv.ID, DisplayName: name,
				FromScope: mv.From.Library.Scope, FromScopeID: mv.From.Library.ScopeID, FromPath: mv.From.Path, FromURI: mv.FromURI,
				ToScope: mv.Scope, ToScopeID: mv.ScopeID, ToPath: mv.Path, ToURI: mv.URI,
				UserID: claims.Sub, UserEmail: who,
			})
			return nil
		})
	}
	_ = g.Wait() // the recorder logs its own failures
}
