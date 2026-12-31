package foldermove

import (
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Entry is one file a move carried.
type Entry struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	URI     string `json:"uri"`
	FromURI string `json:"from_uri"`
}

// Conflict is a name already taken where the folder would go.
type Conflict struct {
	// URI is the address, and Name what holds it: a file's name, empty when
	// the caller cannot open it.
	URI  string `json:"uri" example:"mcp://persona/marketing/drafts/brand-guide/logo.svg"`
	Name string `json:"name,omitempty" example:"Logo"`
}

// Sites is the sites a move affects: the names of the ones the caller can
// open, and how many others there are.
type Sites struct {
	Names  []string `json:"names"`
	Others int      `json:"others,omitempty"`
}

// any reports whether there is one.
func (s Sites) any() bool { return len(s.Names) > 0 || s.Others > 0 }

// Answer is a move: the plan of one, or what one did.
type Answer struct {
	Scope     resource.Scope `json:"scope" example:"user"`
	ScopeID   string         `json:"scope_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	From      string         `json:"from" example:"drafts/brand-guide"`
	ToScope   resource.Scope `json:"to_scope" example:"persona"`
	ToScopeID string         `json:"to_scope_id,omitempty" example:"marketing"`
	To        string         `json:"to" example:"drafts/brand-guide"`
	DryRun    bool           `json:"dry_run,omitempty"`
	Files     int            `json:"files" example:"340"`
	SizeBytes int64          `json:"size_bytes" example:"73400320"`
	// Folders is how many folders move, the named one and the empty ones
	// included.
	Folders int `json:"folders" example:"12"`
	// Conflicts names up to 20 of the names already taken, and ConflictCount
	// is all of them. One refuses the move.
	Conflicts     []Conflict `json:"conflicts"`
	ConflictCount int        `json:"conflict_count"`
	// Sites serve files of the folder where it is, and stop serving them once
	// it moves. SitesAfter serve the folder it goes into.
	Sites      Sites `json:"sites"`
	SitesAfter Sites `json:"sites_after"`
	// Confirm is what a move of a folder a site serves passes back.
	Confirm string `json:"confirm,omitempty" example:"5d41402abc4b2a76b9719d911017c592"`
	// ReadersNow and ReadersAfter are who can open the files.
	ReadersNow   string `json:"readers_now" example:"only you, and administrators"`
	ReadersAfter string `json:"readers_after" example:"everyone in the marketing persona, and administrators"`
	// Moved is each file moved; empty for a dry run.
	Moved []Entry `json:"moved"`
}

// RefusedError is a move refused whole, with the status that says why and, where
// the caller may see it, the plan it was refused on or what is in a folder too
// large to move.
type RefusedError struct {
	Status   int
	Plan     *Answer
	TooLarge *TooLarge
	msg      string
	cause    error
}

func (e *RefusedError) Error() string { return e.msg }

func (e *RefusedError) Unwrap() error { return e.cause }

// refuseAs refuses with an error's own words.
func refuseAs(status int, err error) *RefusedError { return refuse(status, err, "%s", err.Error()) }

func refuse(status int, cause error, format string, args ...any) *RefusedError {
	return &RefusedError{Status: status, cause: cause, msg: fmt.Sprintf(format, args...)}
}
