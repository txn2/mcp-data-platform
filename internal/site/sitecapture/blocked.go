package sitecapture

import (
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/headless/policynotes"
)

const (
	// maxBlocked is how many of the things a page's policy stopped a capture
	// lists (#3743), and maxNamedBlocked how many its note names.
	maxBlocked      = 50
	maxNamedBlocked = 3
)

// Blocks is what the page's own Content-Security-Policy stopped (#3743).
// Absent for a page with no policy, or one that stopped nothing.
type Blocks struct {
	Blocked []policynotes.Blocked `json:"blocked,omitempty"`
	// BlockedMore is how many more were stopped than Blocked lists.
	BlockedMore int `json:"blocked_more,omitempty" example:"150"`
}

// mergeBlocked adds what was stopped at one size to that of the sizes before
// it. Each size draws the same page, so a thing stopped at several is listed
// once, as often as at the size where it was stopped most.
func mergeBlocked(have, add []policynotes.Blocked) []policynotes.Blocked {
	for _, b := range add {
		i := slices.IndexFunc(have, func(h policynotes.Blocked) bool { h.Count = b.Count; return h == b })
		if i < 0 {
			have = append(have, b)
			continue
		}
		have[i].Count = max(have[i].Count, b.Count)
	}
	return have
}

// blocksOf is all as a capture lists it.
func blocksOf(all []policynotes.Blocked) Blocks {
	n := min(len(all), maxBlocked)
	return Blocks{Blocked: all[:n:n], BlockedMore: len(all) - n}
}

// blockedNotes says in words what the page's policy stopped, and how inline
// code is allowed.
func blockedNotes(b Blocks) []string {
	if len(b.Blocked) == 0 {
		return nil
	}
	total := len(b.Blocked) + b.BlockedMore
	named := make([]string, 0, maxNamedBlocked+1)
	for _, one := range b.Blocked[:min(len(b.Blocked), maxNamedBlocked)] {
		named = append(named, one.Directive+" stopped "+blockedWord(one))
	}
	if more := total - len(named); more > 0 {
		named = append(named, fmt.Sprintf("and %d more", more))
	}
	notes := []string{fmt.Sprintf("The page's own Content-Security-Policy stopped %d different things, listed in blocked: %s.", total, strings.Join(named, ", "))}
	if total == 1 {
		notes[0] = fmt.Sprintf("The page's own Content-Security-Policy stopped one thing, listed in blocked: %s.", named[0])
	}
	if b.BlockedMore > 0 {
		notes = append(notes, fmt.Sprintf("blocked lists the first %d; %d more were stopped.", len(b.Blocked), b.BlockedMore))
	}
	if slices.ContainsFunc(b.Blocked, func(o policynotes.Blocked) bool { return o.Hash != "" && !o.Attribute }) {
		notes = append(notes, "To allow an inline script or style, add its hash, in single quotes, to that directive in the site's _headers file, or move the code to a file of the site.")
	}
	if slices.ContainsFunc(b.Blocked, func(o policynotes.Blocked) bool { return o.Attribute }) {
		notes = append(notes, "Code in an attribute, such as onclick or style, is allowed by a hash only with 'unsafe-hashes' in the same directive. Moving it to a file of the site needs neither.")
	}
	return notes
}

// blockedWord is what was stopped, in a sentence.
func blockedWord(b policynotes.Blocked) string {
	what := b.Address
	switch {
	case b.Attribute:
		what = "inline code in an attribute"
	case b.Hash != "" || what == "inline":
		what = "inline code"
	}
	if b.Count > 1 {
		what += fmt.Sprintf(" %d times", b.Count)
	}
	return what
}
