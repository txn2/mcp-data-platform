package resourcebatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// Fate is what became of what a call deleted: it is in Trash until a day, or
// gone for good because the call said permanent (#3349).
type Fate struct {
	Permanent bool `json:"permanent,omitempty"`
	// PurgeAt is when Trash lets go of it; absent when Trash keeps it until
	// somebody deletes it for good.
	PurgeAt *time.Time `json:"purge_at,omitempty"`
}

// ForGood reports whether a delete of a file skips Trash: when the call says so,
// and when a managed script's call says nothing. A script deletes what it is
// finished with, such as an upload it has read or a file that held a key, and
// was written when a delete removed the content at once; nobody looks in Trash
// for it.
func ForGood(ctx context.Context, said *bool) bool {
	if said != nil {
		return *said
	}
	return mcpcontext.CallSource(ctx) == mcpcontext.SourceScript
}

// FateOf is the fate of what is deleted now, on a deployment whose Trash
// keeps things for kept; 0 is until somebody deletes them for good.
func FateOf(permanent bool, kept time.Duration) Fate {
	if permanent || kept <= 0 {
		return Fate{Permanent: permanent}
	}
	at := time.Now().UTC().Add(kept)
	return Fate{PurgeAt: &at}
}

// Says tells the caller where it is now. restore is how it is brought back,
// and again what the call to delete it for good names.
func (f Fate) Says(restore, again string) string {
	if f.Permanent {
		return "Deleted for good: the content and every version are removed from storage, and nothing brings them back."
	}
	until := "until somebody deletes it for good"
	if f.PurgeAt != nil {
		until = "until " + f.PurgeAt.Format("2 January 2006")
	}
	return "In Trash " + until + ", with the version history. " + restore +
		" To delete it for good now, call this again with permanent=true and " + again + "."
}

// How a file, and an asset or a collection, comes back out of Trash.
const (
	RestoreFile = "A person can restore it in the portal (Assets, Trash)."
	RestoreItem = "Bring it back with action=restore, or in the portal (Assets, Trash)."
)

// Item answers the delete of one asset or collection: name is what it is and
// field the argument that names it.
func Item(f Fate, field, name, id string) map[string]any {
	out := map[string]any{field: id, "message": name + " deleted. " + f.Says(RestoreItem, field+" "+id)}
	if f.PurgeAt != nil {
		out["purge_at"] = f.PurgeAt
	}
	if f.Permanent {
		out["permanent"] = true
	}
	return out
}

const separator = ", "

// Refusal is what a delete without force says of a file something points at:
// holds are what, and tables the ones registered over it.
func Refusal(reference string, holds Holds, tables []string) string {
	uses := holds.Describe()
	switch len(tables) {
	case 0:
	case 1:
		uses = append(uses, "the table "+tables[0]+" is registered over it")
	default:
		uses = append(uses, fmt.Sprintf("%d tables are registered over it: %s", len(tables), strings.Join(tables, separator)))
	}
	msg := fmt.Sprintf("Not deleted: %s. Deleting it leaves each of those pointing at a file that is "+
		"not there. Open %s in the portal to see exactly what depends on it, or call this again with "+
		"force=true to delete it and break them.", strings.Join(uses, separator), reference)
	if holds.More {
		msg += " More point at it than were counted."
	}
	return msg
}

// Deleted says what the delete of one file took with it: broke is what a
// forced one left pointing at it, and tables what was registered over it.
func Deleted(f Fate, uri, id string, broke, tables []string) string {
	msg := fmt.Sprintf("Deleted %s. %s The reference and the uri it was reachable by now resolve to nothing.",
		uri, f.Says(RestoreFile, "reference mcp:resource:"+id))
	if len(broke) > 0 {
		msg += " It was forced past what still pointed at it: " + strings.Join(broke, separator) +
			". Each of those now points at a file that is not there."
	}
	// "unregistered" rather than "dropped": taking the table down is
	// best-effort by contract, and the registration is what definitively goes.
	switch len(tables) {
	case 0:
	case 1:
		msg += " The table registered over it was unregistered with it: " + tables[0] + "."
	default:
		msg += fmt.Sprintf(" The %d tables registered over it were unregistered with it: %s.", len(tables), strings.Join(tables, separator))
	}
	return msg
}

// RequireAddress refuses a call that named neither of the two ways to say which
// file it means. Said here rather than left to the address validator because
// the caller's mistake is having named nothing, and "path is required" answers
// a question they were not asking.
func RequireAddress(path, filename string) error {
	if strings.TrimSpace(path) != "" || strings.TrimSpace(filename) != "" {
		return nil
	}
	return errors.New("name the file to act on: either its mcp:resource:<id> reference, or the address it " +
		"is filed at as scope, path and filename. Nothing was changed")
}
