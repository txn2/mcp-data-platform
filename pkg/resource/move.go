package resource

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/libscope"
)

// MoveEvent describes one resource refiled, as the audit trail records it: who
// moved what, out of which library and folder and into which.
//
// Both URIs are carried because the move rewrites the address. An event naming
// only the resource id would answer "who published this to everyone" but not
// "what is the address a knowledge page written last year still cites", and the
// second question is the one an alias exists to answer.
//
// A relocation that changes only the folder is the same event with the two
// library halves equal, and it is one event even when the library changes in the
// same request: the resource took one new address, so the trail records one move
// to it (#1528).
type MoveEvent struct {
	ResourceID  string
	DisplayName string
	FromScope   Scope
	FromScopeID string
	FromPath    string
	FromURI     string
	ToScope     Scope
	ToScopeID   string
	ToPath      string
	ToURI       string
	UserID      string
	UserEmail   string
}

// Destination is where a resource is being refiled: the library, and the folder
// path inside it. Both halves travel together because they are the two halves of
// one URI (#1528).
type Destination struct {
	Scope   Scope
	ScopeID string
	Path    string
	// VisibleFrom and VisibleUntil change when sites show the file (#3253) in
	// the same write.
	VisibleFrom, VisibleUntil *string
}

// MoveRecorder records a completed move.
//
// Implementations are best-effort and must not fail the move: the resource has
// already been refiled by the time this is called, and refusing to report a
// completed write because its audit row would not persist would be a lie about
// what happened. Recording is off entirely when audit is disabled, which is why
// every call site tolerates a nil recorder.
type MoveRecorder interface {
	RecordMove(ctx context.Context, ev MoveEvent)
}

// FolderMoveEvent is one folder moved with everything in it (#3570): both
// places, and how many files went. The files' own events say what address each
// one now has.
type FolderMoveEvent struct {
	From, To         ScopeFilter
	FromPath, ToPath string
	Files            int
	UserID           string
	UserEmail        string
}

// ErrMoveForbidden is returned when the caller may modify the resource but may
// not file it in the library they named.
var ErrMoveForbidden = errors.New("insufficient permissions for target library")

// moveConflictError reports that the target library already holds a resource at
// the address the moved one would take. It names the occupant, because the
// person moving the file cannot see the other library's contents and "that
// address is taken" with nothing else is an error they can do nothing about.
type moveConflictError struct{ msg string }

func (e *moveConflictError) Error() string { return e.msg }

// IsMoveConflict reports whether an error from MoveResource means another
// resource already answers at the destination URI.
func IsMoveConflict(err error) bool {
	var c *moveConflictError
	return errors.As(err, &c) || errors.Is(err, ErrURIConflict)
}

// invalidPathError marks a destination folder path that breaks the path rules.
// It is a type rather than a wrapped sentinel so the sentence ValidatePath wrote
// -- which names the rule that was broken -- reaches the person unchanged.
type invalidPathError struct{ msg string }

func (e *invalidPathError) Error() string { return e.msg }

// IsInvalidPath reports whether an error names an unusable folder path, so a
// caller several layers above ValidatePath answers 400 rather than treating it
// as a failure of its own.
func IsInvalidPath(err error) bool {
	var e *invalidPathError
	return errors.As(err, &e)
}

// MoveResource refiles an existing resource: in another library, in another
// folder of the one it is in, or both at once.
//
// The caller has already established that claims may modify res
// (CanModifyResource); this checks the destination half and performs the write.
// It returns the resource's new URI, or ("", nil) when the resource already
// lives at that address -- refiling a file where it already is is not an error,
// and refusing it would make an idempotent PATCH fail.
//
// The comparison that decides "already there" includes the URI the destination
// composes, not just the library and the path columns. A row whose stored URI
// disagreed with its folder -- which every category edit before #1528 produced --
// is at the right destination by both columns and still answers at the wrong
// address, and saving the folder it already shows is how a person repairs it.
//
// The blob is not copied and the reference rows are not touched. An asset or a
// prompt that declared this resource keeps rendering it: both key on the
// resource id, and the serve-time rewrite matches the URI string recorded on the
// reference row, which is what the author wrote and stays what they wrote.
func MoveResource(ctx context.Context, deps Deps, claims *Claims, res *Resource, to Destination) (string, error) {
	_, uri, err := checkRelocation(claims, res, to, deps.URIScheme)
	if err != nil || uri == "" {
		return "", err
	}

	if err := checkLibraryExists(ctx, res, to); err != nil {
		return "", err
	}
	times, err := parseTimes(res, siteTimes{From: to.VisibleFrom, Until: to.VisibleUntil})
	if err != nil {
		return "", err
	}

	if err := checkURIFree(ctx, deps, res.ID, uri); err != nil {
		return "", err
	}

	// Where the resource is being taken from is read before the write, not
	// after. A store is free to hand back the same *Resource it later mutates,
	// and every "from" field -- the alias recorded, the audit event's origin --
	// would then name the destination on both sides.
	ev := MoveEvent{
		ResourceID: res.ID, DisplayName: res.DisplayName,
		FromScope: res.Scope, FromScopeID: res.ScopeID, FromPath: res.Path, FromURI: res.URI,
		ToScope: to.Scope, ToScopeID: to.ScopeID, ToPath: to.Path, ToURI: uri,
		UserID: claims.Sub, UserEmail: PersonAddress(*claims),
	}
	dest := Move{ID: res.ID, Scope: to.Scope, ScopeID: to.ScopeID, Path: to.Path, URI: uri, FromURI: res.URI, From: fromOf(res), Times: times}
	if err := deps.Store.Move(ctx, []Move{dest}); err != nil {
		if errors.Is(err, ErrURIConflict) {
			return "", &moveConflictError{msg: fmt.Sprintf(
				"another resource already answers at %s; rename or remove it first", uri)}
		}
		if isInvalid(err) {
			return "", err
		}
		return "", fmt.Errorf("refiling resource: %w", err)
	}

	// No-op without a recorder (audit disabled, or no database), and never fails
	// the move: the resource has already been refiled, and refusing to report a
	// completed write because its audit row would not persist would be a lie
	// about what happened.
	if deps.MoveRecorder != nil {
		deps.MoveRecorder.RecordMove(ctx, ev)
	}
	return uri, nil
}

// checkLibraryExists refuses a move to a project that does not exist. A file
// already in a deleted project's folder is still refiled inside it.
func checkLibraryExists(ctx context.Context, res *Resource, to Destination) error {
	if res.Scope == to.Scope && res.ScopeID == to.ScopeID {
		return nil
	}
	return libscope.CheckExists(ctx, string(to.Scope), to.ScopeID)
}

// checkRelocation validates the destination and resolves the address it
// composes, or reports ("", nil) when the resource already answers there.
//
// The "already there" test includes the composed URI, not just the two columns.
// A row whose stored URI disagreed with its folder -- which every category edit
// before #1528 produced -- is at the right destination by both columns and
// still answers at the wrong address, and saving the folder it already shows is
// how a person repairs it.
func checkRelocation(claims *Claims, res *Resource, to Destination, configured string) (scheme, uri string, err error) {
	if err := ValidateScope(to.Scope, to.ScopeID); err != nil {
		return "", "", err
	}
	if err := libscope.CheckFilePath(to.Path, ValidatePath); err != nil {
		return "", "", &invalidPathError{msg: err.Error()}
	}
	scheme = configured
	if scheme == "" {
		scheme = DefaultURIScheme
	}
	uri = RelocatedURI(scheme, res, to.Scope, to.ScopeID, to.Path)
	if alreadyThere(res, to, uri) {
		return scheme, "", nil
	}
	// Only a change of library needs authority over a library. A person who may
	// modify the resource may file it anywhere inside the one it is already in,
	// except that a person whose say in Global is a folder grant files it only
	// where a grant reaches (#2684): the source folder being theirs does not
	// make every Global folder theirs.
	switch {
	case res.Scope != to.Scope || res.ScopeID != to.ScopeID:
		if !canMoveToLibrary(*claims, to.Scope, to.ScopeID, to.Path) {
			return "", "", ErrMoveForbidden
		}
	case to.Scope == ScopeGlobal && !CanWriteScope(*claims, to.Scope, to.ScopeID):
		if !granted(*claims, to.Scope, to.Path) {
			return "", "", ErrMoveForbidden
		}
	}
	return scheme, uri, nil
}

// alreadyThere reports whether the resource holds the destination in full: the
// library, the folder, AND the address the two compose.
//
// The address is part of the comparison because the two columns and the URI
// could disagree: every category edit before #1528 left the URI alone, so a row
// can be at the right destination by both columns and still answer at the wrong
// address. Saving the folder it already shows is how a person repairs it.
func alreadyThere(res *Resource, to Destination, uri string) bool {
	return res.Scope == to.Scope && res.ScopeID == to.ScopeID &&
		res.Path == to.Path && res.URI == uri
}

// checkURIFree refuses a move onto an address another resource occupies, naming
// the occupant.
//
// The comparison on the returned URI is what separates a live collision from an
// alias. GetByURI resolves an address a resource has vacated as well as one it
// holds, so a hit whose own URI is not the address asked about is a previous
// occupant -- exactly the case a move onto that address is allowed to reclaim,
// and the case the store's own write clears the alias for.
//
// A read that fails is not a free address: a move that then hit the UNIQUE
// constraint would report a database error where the answer was "taken", so the
// failure is surfaced.
func checkURIFree(ctx context.Context, deps Deps, id, uri string) error {
	existing, err := deps.Store.GetByURI(ctx, uri)
	if err != nil {
		if IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("checking target library: %w", err)
	}
	if existing == nil || existing.ID == id || existing.URI != uri {
		return nil
	}
	return &moveConflictError{msg: fmt.Sprintf(
		"%q already answers at %s; rename or remove it first",
		existing.DisplayName, uri)}
}
