package site

import (
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

// RefPrefix starts the reference that names a site's files to the tools that
// read and edit content.
const RefPrefix = refscheme.Site

const refParts = 3

// Ref names part of an environment's file tree: one file, a folder when Path
// ends in a slash, or the whole tree when Path is empty.
type Ref struct {
	Site        string
	Environment string
	Path        string
	// Rendered reads what a release serves rather than the source it was
	// rendered from (#2920). It is no part of the reference.
	Rendered bool
}

// IsFile reports whether the reference names one file.
func (r Ref) IsFile() bool { return r.Path != "" && !strings.HasSuffix(r.Path, "/") }

// IsRef reports whether s is a site reference.
func IsRef(s string) bool { return strings.HasPrefix(refscheme.Canon(s), RefPrefix) }

// ParseRef reads mcp:site:<site>/<environment>[/<path>].
func ParseRef(s string) (Ref, error) {
	rest, ok := strings.CutPrefix(refscheme.Canon(s), RefPrefix)
	if !ok {
		return Ref{}, fmt.Errorf("not a site reference: %q", s)
	}
	parts := strings.SplitN(rest, "/", refParts)
	if len(parts) < refParts-1 || parts[0] == "" || parts[1] == "" {
		return Ref{}, fmt.Errorf("site reference %q: %s<site>/<environment>, then an optional file path", s, RefPrefix)
	}
	if err := ValidateEnvironment(parts[1]); err != nil {
		return Ref{}, fmt.Errorf("site reference %q: %w", s, err)
	}
	env, _ := CanonicalEnvironment(parts[1])
	ref := Ref{Site: parts[0], Environment: env}
	if len(parts) == refParts {
		ref.Path = parts[2]
	}
	return ref, nil
}
