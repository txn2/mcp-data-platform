// Package libscope is the libraries a managed resource is filed in: the one
// list every tool, export and mount reads the scope it is given from (#3567).
//
// Who reads and writes a library is pkg/resource's permission rule. A scope
// that rule knows and this list does not is refused by resource.ValidateScope,
// so it cannot be added to the rule and forgotten in a tool.
package libscope

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The libraries.
const (
	User    = "user"
	Persona = "persona"
	Project = "project"
	Global  = "global"
)

// Trash is the scope_id of the user library the files in Trash are in (#3349).
// No person's subject holds a unit separator, so it is nobody's.
const Trash = "\x1ftrash"

// Discussions is the folder of a project's library that holds the files of its
// discussions: those of an item or a page in a folder of its own (#3595), and
// those of the project's topics in the folder itself (#3597).
const Discussions = "discussions"

// InDiscussions reports whether a folder of a project's library holds files of
// its discussions.
func InDiscussions(path string) bool {
	return path == Discussions || strings.HasPrefix(path, Discussions+"/")
}

// GeneralID is the id of General, the chat that everyone is in (#3611).
const GeneralID = "general"

// GeneralChat is the folder of the Global library that holds the files sent in
// General.
const GeneralChat = "chat"

// InConversation reports whether a folder of a library holds files that people
// attached to what they said: to the discussions of a project, or in General. They may
// add one there whatever they may write elsewhere in the library.
func InConversation(scope, path string) bool {
	return scope == Project && InDiscussions(path) || scope == Global && path == GeneralChat
}

// JSON is All as a JSON array, for a tool schema written as text.
const JSON = `["` + User + `", "` + Persona + `", "` + Project + `", "` + Global + `"]`

// Words is All as a sentence names them.
const Words = User + ", " + Persona + ", " + Project + " or " + Global

// All is every library, narrowest audience first.
func All() []string { return []string{User, Persona, Project, Global} }

// Known reports whether scope is a library.
func Known(scope string) bool { return slices.Contains(All(), scope) }

// Check refuses a scope that is no library, and a scope_id the library does
// not take or lacks.
func Check(scope, scopeID string) error {
	switch {
	case !Known(scope):
		return fmt.Errorf("unknown scope: %q is not one of %s", scope, Words)
	case scope == Global && scopeID != "":
		return errors.New("scope_id must be empty for global scope: there is one global library")
	case scope != Global && strings.TrimSpace(scopeID) == "":
		return fmt.Errorf("scope_id is required for %s scope", scope)
	}
	return nil
}
