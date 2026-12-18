// Package tablename makes the name a table registration takes: a filename or
// a suggestion as an identifier Trino accepts unquoted, prefixed by the
// persona that registered it.
package tablename

import (
	"strings"
	"unicode"
)

// maxTableNameLength bounds a generated table name. It is well inside what
// Trino accepts and leaves room for the persona prefix.
const maxTableNameLength = 96

// nameSeparator joins the parts of a generated identifier and is what a run of
// unusable characters collapses to.
const nameSeparator = "_"

// Slugify turns a filename or a person's suggestion into a table name
// Trino accepts unquoted: lowercase, alphanumeric and underscore, never
// leading with a digit.
func Slugify(raw string) string {
	// A filename's extension is not part of what the table is called.
	if idx := strings.LastIndex(raw, "."); idx > 0 {
		raw = raw[:idx]
	}

	slug := strings.Trim(collapseToIdentifier(raw), nameSeparator)
	if slug == "" {
		return ""
	}
	// An identifier may not lead with a digit, and a name that did would have
	// to be quoted everywhere it was written.
	if slug[0] >= '0' && slug[0] <= '9' {
		slug = "t" + nameSeparator + slug
	}
	if len(slug) > maxTableNameLength {
		slug = strings.Trim(slug[:maxTableNameLength], nameSeparator)
	}
	return slug
}

// collapseToIdentifier lowercases, keeps letters and digits, and turns every
// run of anything else into one separator.
func collapseToIdentifier(raw string) string {
	var b strings.Builder
	separated := false
	for _, r := range strings.ToLower(raw) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			_, _ = b.WriteRune(r)
			separated = false
		case !separated && b.Len() > 0:
			_, _ = b.WriteString(nameSeparator)
			separated = true
		}
	}
	return b.String()
}

// Prefixed is the name a registration takes: the persona, then the
// slug.
//
// The scratch schema is one shared workspace -- everyone granted the
// connection sees every table in it, and resource and asset permissions are
// not carried into Trino. The prefix is not a boundary and does not pretend to
// be one; it is what keeps two people who both registered "vendors" from
// colliding on the name, and what tells a reader of the schema whose working
// table they are looking at.
func Prefixed(persona, slug string) string {
	prefix := Slugify(persona)
	if prefix == "" || strings.HasPrefix(slug, prefix+nameSeparator) {
		return slug
	}
	return prefix + nameSeparator + slug
}
