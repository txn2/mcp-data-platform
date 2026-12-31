// Package secretref is the reference to a stored secret a caller writes into
// a request, `{{secret:<name>}}`, and the redaction of a secret's value from
// whatever comes back (#2051).
//
// A placeholder is filled at the last moment, as the request is built for
// sending, so everything that records the call (the audit row, the call
// record, a script's recording, the arguments a cut response hands back)
// holds the placeholder and never the value. What the upstream sends back is
// then put through a Redactor holding the values the request carried, so an
// upstream that echoes one cannot hand it to the caller.
//
// The package knows nothing about where secrets are stored or who may use
// them: a Lookup answers for one name, and refuses by name.
package secretref

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// NamePattern is the grammar of a secret's name: lower case, digits, and
// . _ - after the first character. It is narrow so a name reads the same in
// a placeholder, a URL and a log line.
const NamePattern = `[a-z0-9][a-z0-9_.-]{0,62}`

// nameRE is NamePattern anchored.
var nameRE = regexp.MustCompile(`^` + NamePattern + `$`)

// ValidName reports whether name is one a secret can be stored under.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// opener and totpOpener are how every placeholder starts: a secret's value,
// or the current one-time code of an authenticator seed (#2065). A string
// holding either that is not a whole, well-formed placeholder is refused
// rather than sent as written.
const (
	opener     = "{{secret:"
	totpOpener = "{{totp:"
)

// AppPrefix opens the name of a secret an application stores for its own
// runs (#3116): app/<application>/<name>. No administrator's secret can be
// called so, since NamePattern has no '/'.
const AppPrefix = "app/"

// AppNamePattern is the grammar of an application secret's name: the
// application's name, then the name its script gave it.
const AppNamePattern = `app/[a-z][a-z0-9-]{0,62}/` + NamePattern

// PlaceholderNamePattern is every name a placeholder may hold.
const PlaceholderNamePattern = `(?:` + AppNamePattern + `|` + NamePattern + `)`

// AppName splits an application secret's name into the application's name
// and the secret's own, and reports whether name is one.
func AppName(name string) (app, secret string, ok bool) {
	rest, found := strings.CutPrefix(name, AppPrefix)
	if !found {
		return "", "", false
	}
	app, secret, found = strings.Cut(rest, "/")
	if !found || !appNameRE.MatchString(name) {
		return "", "", false
	}
	return app, secret, true
}

// appNameRE is AppNamePattern anchored.
var appNameRE = regexp.MustCompile(`^` + AppNamePattern + `$`)

// placeholderRE matches one placeholder: its kind, then its name.
var placeholderRE = regexp.MustCompile(`\{\{(secret|totp):(` + PlaceholderNamePattern + `)\}\}`)

// escapedPlaceholderRE matches a placeholder as path_params substitution
// left it: braces and colon percent-escaped, the colon as it is in one escaped
// by hand.
var escapedPlaceholderRE = regexp.MustCompile(`(?i)%7B%7B(secret|totp)(?::|%3A)((?:app(?:/|%2F)[a-z][a-z0-9-]{0,62}(?:/|%2F))?` + NamePattern + `)%7D%7D`)

// escapedSlash is '/' as path_params substitution leaves it in an
// application secret's name.
var escapedSlash = regexp.MustCompile(`(?i)%2F`)

// TOTPPrefix qualifies the name a {{totp:<name>}} placeholder is looked up
// by: Lookup is asked for "totp:<name>", which no secret can be called, so
// one lookup answers both kinds and tells them apart.
const TOTPPrefix = "totp:"

// TOTPName is the name a lookup is asked for to fill {{totp:<name>}}.
func TOTPName(name string) string { return TOTPPrefix + name }

// IsTOTPName reports whether a lookup was asked for a one-time code, and
// returns the secret's own name.
func IsTOTPName(qualified string) (string, bool) {
	return strings.CutPrefix(qualified, TOTPPrefix)
}

// lookupName is the name a lookup is asked for, for one placeholder match.
func lookupName(kind, name string) string {
	if strings.EqualFold(kind, "totp") {
		return TOTPName(name)
	}
	return name
}

// Lookup returns a secret's value, or an error that names the secret and
// says why it may not be used here. A {{totp:<name>}} placeholder is looked
// up as TOTPName(name), and answered with the current code.
type Lookup func(name string) (string, error)

// ErrMalformed is wrapped by the refusal of text that opens a placeholder
// and does not complete one.
var ErrMalformed = errors.New("malformed secret placeholder")

// Fill replaces each placeholder in s with its secret's value as escape
// writes it. A placeholder whose lookup fails fails the fill, and so does
// text that opens a placeholder without completing one: neither is ever
// sent as written.
func Fill(s string, lookup Lookup, escape func(string) string) (string, error) {
	if !HasPlaceholder(s) {
		return s, nil
	}
	var failed error
	out := placeholderRE.ReplaceAllStringFunc(s, func(m string) string {
		if failed != nil {
			return m
		}
		sub := placeholderRE.FindStringSubmatch(m)
		value, err := lookup(lookupName(sub[1], sub[2]))
		if err != nil {
			failed = err
			return m
		}
		return escape(value)
	})
	if failed != nil {
		return "", failed
	}
	if Malformed(s) {
		return "", fmt.Errorf("write {{secret:<name>}} or {{totp:<name>}}, where a name is lower case letters, digits, '.', '_' and '-': %w", ErrMalformed)
	}
	return out, nil
}

// FillPath fills the placeholders of a request path. One that path_params
// substitution put there has its value encoded whole, as any parameter's is
// (#3727). One the caller wrote into the path keeps a colon in its value
// readable, as the rest of that path is sent. Neither can add a segment, a
// query or a host.
func FillPath(path string, lookup Lookup) (string, error) {
	return fillEscaped(path, lookup, pathtemplate.Escape, pathtemplate.EscapeSegment)
}

// FillQuery fills the placeholders of a query written after a path (#3728).
// The value is encoded whole, so it cannot start another parameter.
func FillQuery(query string, lookup Lookup) (string, error) {
	return fillEscaped(query, lookup, pathtemplate.Escape, pathtemplate.Escape)
}

// fillEscaped fills the placeholders of text that is part of a URL, in either
// form it carries one: percent-escaped, whose value is written by escaped, or
// as the caller wrote it, whose value is written by plain.
func fillEscaped(text string, lookup Lookup, escaped, plain func(string) string) (string, error) {
	var failed error
	out := escapedPlaceholderRE.ReplaceAllStringFunc(text, func(m string) string {
		sub := escapedPlaceholderRE.FindStringSubmatch(m)
		value, err := lookup(lookupName(sub[1], escapedSlash.ReplaceAllString(sub[2], "/")))
		if err != nil && failed == nil {
			failed = err
		}
		return escaped(value)
	})
	if failed != nil {
		return "", failed
	}
	return Fill(out, lookup, plain)
}

// SetInQuery writes a credential into a URL's query under name, in place of
// anything the caller gave under that name: at the end, where every server
// reads it as a parameter of its own. The rest of the query is left as it was
// written.
func SetInQuery(u *url.URL, name, credential string) {
	u.RawQuery = pathtemplate.SetQuery(pathtemplate.DropQuery(u.RawQuery, name), name, credential)
}

// Raw writes a value as it is: for a body object, query values and header
// values, which are encoded on their way out.
func Raw(s string) string { return s }

// JSONString writes a value as the inside of a JSON string, for a body sent
// as JSON text.
func JSONString(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

// FillValue fills every string in a JSON-shaped value (maps, lists and
// strings, nested), returning a copy: the value the caller passed is the
// one recorded, and keeps its placeholders. Map keys are filled too.
func FillValue(v any, lookup Lookup) (any, error) {
	switch v := v.(type) {
	case string:
		return Fill(v, lookup, Raw)
	case map[string]any:
		return fillMap(v, lookup)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			filled, err := FillValue(item, lookup)
			if err != nil {
				return nil, err
			}
			out[i] = filled
		}
		return out, nil
	default:
		return v, nil
	}
}

// fillMap is FillValue of a map, keys and values both.
func fillMap(m map[string]any, lookup Lookup) (map[string]any, error) {
	out := make(map[string]any, len(m))
	for k, item := range m {
		key, err := Fill(k, lookup, Raw)
		if err != nil {
			return nil, err
		}
		if out[key], err = FillValue(item, lookup); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// FillStrings fills the values of a string map, returning a copy.
func FillStrings(m map[string]string, lookup Lookup) (map[string]string, error) {
	out := make(map[string]string, len(m))
	for k, v := range m {
		filled, err := Fill(v, lookup, Raw)
		if err != nil {
			return nil, err
		}
		out[k] = filled
	}
	return out, nil
}
