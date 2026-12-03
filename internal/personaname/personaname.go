// Package personaname is the one reading of a resolved persona name (#2882):
// a person holding several personas resolves to one persona whose name joins
// theirs with Separator, primary first. It is a leaf so pkg/middleware, which
// pkg/persona imports, reads names the same way; pkg/persona re-exports it.
package personaname

import (
	"slices"
	"strings"
)

// Separator joins the names of the personas a person holds. A persona's own
// name cannot contain it. SQL that matches a grant against a resolved name
// splits on the same character: string_to_array($n, '+').
const Separator = "+"

// Names returns the personas a resolved name stands for, primary first;
// nothing for an empty name.
func Names(name string) []string {
	if name == "" {
		return []string{}
	}
	return strings.Split(name, Separator)
}

// Holds reports whether one of the personas a resolved name stands for is
// named want.
func Holds(name, want string) bool {
	if want == "" || name == "" {
		return false
	}
	if name == want {
		return true
	}
	// Walked, never split into a slice: every tool call asks it (#2716).
	for held := range strings.SplitSeq(name, Separator) {
		if held == want {
			return true
		}
	}
	return false
}

// HoldsAny reports whether the resolved name holds any of wants.
func HoldsAny(name string, wants []string) bool {
	return slices.ContainsFunc(wants, func(w string) bool { return Holds(name, w) })
}

// Primary is the first persona a resolved name stands for.
func Primary(name string) string {
	primary, _, _ := strings.Cut(name, Separator)
	return primary
}
