package resource

import (
	"context"
	"fmt"
	"strings"
)

// DefaultURIScheme is used when no scheme is configured.
const DefaultURIScheme = "mcp"

// BuildURI constructs the canonical resource URI from its components: the
// library prefix, the folder path inside it, "" for its top level, and the
// filename.
func BuildURI(scheme string, scope Scope, scopeID, path, filename string) string {
	return URIInLibrary(scheme, scope, scopeID, fileIn(path, filename))
}

// URIInLibrary constructs a resource URI naming a library and a tail within it,
// where tail is the "path/filename" BuildURI composes.
//
// It is separate from BuildURI because the two halves of the tail move
// independently: refiling a resource in another library keeps its folder path,
// and refiling it in another folder keeps its library. Each rewrite composes the
// half it changes with the half it does not and passes the result through here
// (see RelocatedURI).
func URIInLibrary(scheme string, scope Scope, scopeID, tail string) string {
	if scheme == "" {
		scheme = DefaultURIScheme
	}
	switch scope {
	case ScopeGlobal:
		return fmt.Sprintf("%s://global/%s", scheme, tail)
	case ScopePersona:
		return fmt.Sprintf("%s://persona/%s/%s", scheme, scopeID, tail)
	case ScopeUser:
		return fmt.Sprintf("%s://user/%s/%s", scheme, scopeID, tail)
	case ScopeProject:
		return fmt.Sprintf("%s://project/%s/%s", scheme, scopeID, tail)
	default:
		return fmt.Sprintf("%s://unknown/%s", scheme, tail)
	}
}

// RelocatedURI is the URI a resource takes when it is refiled: under the target
// library's prefix, at the target folder path, keeping its own filename.
//
// The filename is read off the stored URI rather than off the row's filename
// column, so a resource whose stored address was minted under an older scheme
// keeps answering at the address its citations use for everything except the
// half being changed. A stored URI that will not parse, or whose tail carries no
// filename, falls back to the row's own filename, which is what the URI would
// have been had it been minted now: that is the only answer available for an
// address the mover never chose, and it is better than refusing the move over
// it.
func RelocatedURI(scheme string, r *Resource, scope Scope, scopeID, path string) string {
	return URIInLibrary(scheme, scope, scopeID, fileIn(path, uriFilename(scheme, r)))
}

// uriFilename is the last segment of a resource's stored URI, falling back to
// its filename column when the stored URI does not parse into one.
func uriFilename(scheme string, r *Resource) string {
	if p, err := ParseURI(scheme, r.URI); err == nil {
		if name := p.Path[strings.LastIndex(p.Path, pathSeparator)+1:]; name != "" {
			return name
		}
	}
	return r.Filename
}

// BuildS3Key constructs the S3 object key for a resource blob.
func BuildS3Key(scope Scope, scopeID, resourceID, filename string) string {
	scopeDir := string(scope)
	scopeIDDir := string(ScopeGlobal)
	if scopeID != "" {
		scopeIDDir = scopeID
	}
	return fmt.Sprintf("resources/%s/%s/%s/%s", scopeDir, scopeIDDir, resourceID, filename)
}

// ParsedURI holds the components extracted from a resource URI.
type ParsedURI struct {
	Scope   Scope
	ScopeID string
	Path    string
}

// ParseURI extracts scope, scopeID, and path from a resource URI.
// Returns an error if the URI does not match the expected format.
func ParseURI(scheme, uri string) (ParsedURI, error) {
	if scheme == "" {
		scheme = DefaultURIScheme
	}
	prefix := scheme + "://"
	rest, ok := strings.CutPrefix(uri, prefix)
	if !ok {
		// The default scheme is read whatever the deployment's is (#2776).
		rest, ok = strings.CutPrefix(uri, DefaultURIScheme+"://")
	}
	if !ok {
		return ParsedURI{}, fmt.Errorf("uri does not start with %s: %s", prefix, uri)
	}
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) < 2 {
		return ParsedURI{}, fmt.Errorf("uri missing path: %s", uri)
	}

	scopeStr := parts[0]
	remainder := parts[1]

	switch scopeStr {
	case string(ScopeGlobal):
		return ParsedURI{Scope: ScopeGlobal, Path: remainder}, nil
	case string(ScopePersona), string(ScopeUser), string(ScopeProject):
		subParts := strings.SplitN(remainder, "/", 2)
		if len(subParts) < 2 {
			return ParsedURI{}, fmt.Errorf("missing scope_id in %s URI: %s", scopeStr, uri)
		}
		return ParsedURI{Scope: Scope(scopeStr), ScopeID: subParts[0], Path: subParts[1]}, nil
	default:
		return ParsedURI{}, fmt.Errorf("unknown scope in URI: %s", scopeStr)
	}
}

// addressFinder reads the resource at an address, the ones a file was moved
// away from included. Store is one.
type addressFinder interface {
	GetByURI(ctx context.Context, uri string) (*Resource, error)
}

// finder reads one stored resource by its id and by its address. Store is one.
type finder interface {
	addressFinder
	Get(ctx context.Context, id string) (*Resource, error)
}

// schemeSep separates an address's scheme from the rest of it; an id never
// holds it.
const schemeSep = "://"

// Find is the resource a caller names by its id or its address, when they may
// open it (CanAccessResource). It is the one lookup behind every surface that
// takes either (#3191, #3196), so no two of them answer differently for one
// file. scheme is the scheme the deployment files resources under.
//
// A file the caller may not open and one that does not exist are the same
// ErrNoSuchResource in the same words. A store that could not answer is
// another error, so "gone" and "the lookup failed" stay two answers.
func (c Claims) Find(ctx context.Context, st finder, scheme, name string) (*Resource, error) {
	if strings.Contains(name, schemeSep) {
		return c.FindAt(ctx, st, scheme, name)
	}
	res, err := st.Get(ctx, name)
	return c.openable(name, res, err)
}

// FindAt is Find for an address. An address is read as it is written, and then,
// as ParseURI reads it, one under the default scheme is read under the
// deployment's own.
func (c Claims) FindAt(ctx context.Context, st addressFinder, scheme, uri string) (*Resource, error) {
	res, err := st.GetByURI(ctx, uri)
	rest, byDefault := strings.CutPrefix(uri, DefaultURIScheme+schemeSep)
	if IsNotFound(err) && byDefault && scheme != "" && scheme != DefaultURIScheme {
		res, err = st.GetByURI(ctx, scheme+schemeSep+rest)
	}
	return c.openable(uri, res, err)
}

// openable is what a lookup of name found, when the caller may open it.
func (c Claims) openable(name string, res *Resource, err error) (*Resource, error) {
	if err != nil && !IsNotFound(err) {
		return nil, fmt.Errorf("could not read the managed resource: %w", err)
	}
	if err != nil || res == nil || !CanAccessResource(c, res) {
		return nil, fmt.Errorf("there is no managed resource %q you can see: %w", name, ErrNoSuchResource)
	}
	return res, nil
}
