package pathtemplate

import (
	"net/url"
	pathpkg "path"
	"slices"
	"strings"
)

// Address is the path argument of a call through the api gateway, read once
// and the same way by everything that decides on the call, records it or sends
// it (#3728): Path is what stands before the first "?", Query what follows it.
// Query is as the caller wrote it, and so is Path but for its unreserved
// characters (plain), which are never escaped.
type Address struct {
	Path  string
	Query string
}

// ReadAddress splits a call's path from the query written after it.
func ReadAddress(written string) Address {
	path, query, _ := strings.Cut(written, "?")
	return Address{Path: plain(path), Query: query}
}

// plain writes a path's unreserved characters as themselves. "/%61dmin" and
// "/admin" are one path to every server (RFC 3986, 6.2.2.2), so they are one
// to every rule that reads it.
func plain(path string) string {
	return unescape(path, isUnreserved)
}

// unescape writes each percent-escape of s whose byte opens reports as that
// byte, and leaves the rest as it is.
func unescape(s string, opens func(byte) bool) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if b, ok := escapedByte(s[i:]); ok && opens(b) {
			_ = out.WriteByte(b)
			i += 2
			continue
		}
		_ = out.WriteByte(s[i])
	}
	return out.String()
}

// String is the address written as one text again.
func (a Address) String() string {
	if a.Query == "" {
		return a.Path
	}
	return a.Path + "?" + a.Query
}

// Encoded is the address as it is sent. Text a URL can hold is left as it was
// written, a percent-escape included, so the upstream is asked for the path the
// route rules read. What a path cannot hold is percent-encoded; a query that
// holds what a query cannot is refused (CheckQuery).
func (a Address) Encoded() (Address, error) {
	if err := CheckQuery(a.Query); err != nil {
		return Address{}, err
	}
	return Address{Path: encode(a.Path, inPath), Query: a.Query}, nil
}

// AddressOf is the address a parsed URL holds, each part as it was written and
// what a URL cannot hold percent-encoded. u.Path is not it: that is decoded, so
// a "/" the URL has as "%2F" would become a new segment.
func AddressOf(u *url.URL) Address {
	path := u.RawPath
	if path == "" {
		path = u.EscapedPath()
	}
	return Address{Path: plain(encode(path, inPath)), Query: encode(u.RawQuery, inQuery)}
}

// Escape writes a value as one piece of a path or a query: every character
// outside RFC 3986's unreserved set percent-encoded, as OpenAPI encodes a path
// parameter (#3727).
func Escape(value string) string {
	return encode(strings.ReplaceAll(value, "%", "%25"), "")
}

// EscapeSegment writes a value so it stays inside one path segment and leaves
// the rest of it readable: "/", "?", "#", "%", "@" (#3123) and what a URL
// cannot hold are escaped, and ":", "=", "&", "+" and "$" are not. It is how a
// path parameter's value has always read to a persona's route rules, so a rule
// written against it keeps its answer now that Escape writes the value sent.
func EscapeSegment(value string) string {
	return strings.ReplaceAll(url.PathEscape(value), "@", "%40")
}

// keptInRules are the characters a followed link keeps escaped in the path a
// route rule reads: decoded, each would read as a different path.
const keptInRules = "/%?#@\r\n\x00"

// RuleForm is the path of a followed link as a route rule reads it: decoded,
// so a rule naming "/items/a:b" fits a link to "/items/a%3Ab", except for the
// characters that would make it another path.
func RuleForm(path string) string {
	return unescape(path, func(b byte) bool { return strings.IndexByte(keptInRules, b) < 0 })
}

// RuleSpellings are the ways a rule that refuses a path may be written for the
// same path: as it is, with its escapes in upper case, and with them read as
// RuleForm reads a path's. An escaped "*", "?", "[" or "\\" stays escaped, since
// a rule's pattern gives those a meaning.
func RuleSpellings(rule string) []string {
	upper := upperEscapes(rule)
	out := []string{rule}
	for _, spelled := range []string{upper, unescape(upper, func(b byte) bool { return strings.IndexByte(keptInRules+`*[\`, b) < 0 })} {
		if !slices.Contains(out, spelled) {
			out = append(out, spelled)
		}
	}
	return out
}

// upperEscapes writes the letters of each percent-escape in upper case: "%2f"
// and "%2F" are one (RFC 3986, 6.2.2.1).
func upperEscapes(path string) string {
	if !strings.Contains(path, "%") {
		return path
	}
	out := []byte(path)
	for i := range out {
		if _, ok := escapedByte(path[i:]); ok {
			copy(out[i:], strings.ToUpper(path[i:i+len("%XX")]))
		}
	}
	return string(out)
}

// Readings are the other paths a server may take path for, for a rule that
// refuses one: "%2f" is "%2F" to all, and many decode it before they route, drop
// a trailing slash and what follows a ";" in a segment, and read "\\" as "/".
// A "%" that starts no escape is itself, as it is once sent (Encoded). None is
// path itself. They are never a reason to allow a call.
func Readings(path string) []string {
	decoded := strings.ReplaceAll(unescape(path, func(byte) bool { return true }), `\`, sep)
	segments := strings.Split(decoded, sep)
	for i, segment := range segments {
		segments[i], _, _ = strings.Cut(segment, ";")
	}
	var out []string
	for _, reading := range []string{upperEscapes(path), upperEscapes(RuleForm(path)), pathpkg.Clean(decoded), pathpkg.Clean(strings.Join(segments, sep))} {
		if reading != path && !slices.Contains(out, reading) {
			out = append(out, reading)
		}
	}
	return out
}

// The characters besides the unreserved ones that a path and a query may hold
// as they are: RFC 3986's, and the brackets browsers and most APIs write
// unescaped (filter[name]=x).
const (
	inPath  = "!$&'()*+,;=:@/[]"
	inQuery = inPath + "?"
)

// encode percent-encodes each byte of s that is not unreserved, not one of
// kept and not part of a percent-escape already there.
func encode(s, kept string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if holds(s[i:], kept) {
			_ = out.WriteByte(s[i])
			continue
		}
		_, _ = out.WriteString("%" + string(hexDigits[s[i]>>4]) + string(hexDigits[s[i]&0xf]))
	}
	return out.String()
}

const hexDigits = "0123456789ABCDEF"

// holds reports whether the first byte of s may stand as it is where kept may:
// it is unreserved, one of kept, or opens a percent-escape.
func holds(s, kept string) bool {
	c := s[0]
	if c == '%' {
		_, ok := escapedByte(s)
		return ok
	}
	return isUnreserved(c) || strings.IndexByte(kept, c) >= 0
}

// isUnreserved reports one of RFC 3986's unreserved characters.
func isUnreserved(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("-._~", c) >= 0
}

// escapedByte is the byte s's leading percent-escape stands for, and whether
// it starts with one.
func escapedByte(s string) (byte, bool) {
	if len(s) < len("%XX") || s[0] != '%' {
		return 0, false
	}
	decoded, err := url.PathUnescape(s[:len("%XX")])
	if err != nil {
		return 0, false
	}
	return decoded[0], true
}
