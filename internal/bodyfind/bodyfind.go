// Package bodyfind searches an API response for text (#3118): the find and
// pattern of api_invoke_endpoint. It runs on what select returned, before the
// answer is fitted to a client's budget, so a match deep inside one long field
// is found where a cut body would have lost it.
package bodyfind

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/calltransform"
)

// The bounds of one search's answer (#3132 decision 17).
const (
	// MaxMatches is how many matches an answer returns; the rest are counted.
	MaxMatches = 50
	// ContextChars is the length, in characters, of the text returned
	// around each match, the match included.
	ContextChars = 300
)

// floatBits is the size of the float64 a JSON number is decoded into.
const floatBits = 64

// ErrorPrefix starts every error this package returns, so a caller can
// tell its refusals apart; the REST route answers them with 400.
const ErrorPrefix = "find: "

var (
	errBoth    = errors.New(ErrorPrefix + "send find or pattern, not both")
	errCovered = errors.New(ErrorPrefix + "a transform covers this call and reads the whole response, so it cannot be searched; call again without find or pattern")
	errEmpty   = errors.New(ErrorPrefix + "pattern matches empty text, so it would match everywhere; make it match at least one character")
)

// Match is one place the text was found.
type Match struct {
	// Path is the field the match is in, as a JSONPath: $ for a body that is
	// one string, $.items[3].body_html for a field of an object in a list.
	Path string `json:"path"`
	// Offset is where the match starts in the field's text, in characters.
	Offset int `json:"offset"`
	// Text is what matched.
	Text string `json:"match"`
	// Context is the field's text around the match, the match included, at
	// most ContextChars characters.
	Context string `json:"context"`
}

// Result is what one search found.
type Result struct {
	// Matches are the first MaxMatches matches, in the body's order; empty,
	// never nil, when nothing matched.
	Matches []Match
	// Total counts every match, those past MaxMatches included.
	Total int
}

// Note says the answer holds only some of the matches; empty when it holds
// them all.
func (r Result) Note() string {
	if r.Total <= len(r.Matches) {
		return ""
	}
	return fmt.Sprintf("The first %d of %d matches are returned. Search for something more particular, or select a part of the response first.", len(r.Matches), r.Total)
}

// Finder is a call's find or pattern, compiled.
type Finder struct {
	literal string
	re      *regexp.Regexp
}

// New compiles a call's find (literal text) or pattern (an RE2 regular
// expression). It returns nil when the call sends neither, and refuses both
// at once, a pattern that does not compile or matches empty text, and either
// on a call a transform covers: a transform masks fields by where they are in
// the whole body, and the text around a match would carry them out unmasked.
func New(ctx context.Context, find, pattern string) (*Finder, error) {
	switch {
	case find == "" && pattern == "":
		return nil, nil //nolint:nilnil // nothing to search for is not an error
	case find != "" && pattern != "":
		return nil, errBoth
	case calltransform.Covered(ctx):
		return nil, errCovered
	case find != "":
		return &Finder{literal: find}, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf(ErrorPrefix+"pattern does not compile: %w", err)
	}
	if re.MatchString("") {
		return nil, errEmpty
	}
	return &Finder{re: re}, nil
}

// Search finds every match in body: in each string of a parsed JSON or XML
// tree, and in each number and boolean as written, or in the whole of a body
// that is text. Object keys are visited in sorted order, so the same body
// gives the same answer.
func (f *Finder) Search(body any) Result {
	r := Result{Matches: []Match{}}
	f.walk("$", body, &r)
	return r
}

func (f *Finder) walk(path string, v any, r *Result) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			f.walk(childPath(path, k), t[k], r)
		}
	case []any:
		for i, e := range t {
			f.walk(itemPath(path, i), e, r)
		}
	default:
		f.walkRaw(path, v, r)
	}
}

// walkRaw visits what is still as written: a walk's merged pages, one raw
// document, or a leaf.
func (f *Finder) walkRaw(path string, v any, r *Result) {
	switch t := v.(type) {
	case []json.RawMessage:
		// A walk's merged pages are their items as written.
		for i, e := range t {
			f.walk(itemPath(path, i), e, r)
		}
	case json.RawMessage:
		f.walk(path, decode(t), r)
	default:
		if text, ok := scalarText(v); ok {
			f.field(path, text, r)
		}
	}
}

// itemPath is the path of a list's i-th item.
func itemPath(path string, i int) string {
	return path + "[" + strconv.Itoa(i) + "]"
}

// scalarText is a leaf value as written, and whether v is a leaf a search
// reads: a string, a number or a boolean.
func scalarText(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case json.Number:
		return t.String(), true
	case float64:
		return strconv.FormatFloat(t, 'f', -1, floatBits), true
	case bool:
		return strconv.FormatBool(t), true
	}
	return "", false
}

// decode is one item of a walk's merged pages as a tree, numbers as written.
// An item that does not parse, which a page the walk accepted cannot hold, is
// searched as its text.
func decode(raw json.RawMessage) any {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return string(raw)
	}
	return v
}

// field searches one field's text, adding what it finds to r.
func (f *Finder) field(path, text string, r *Result) {
	locs := f.find(text)
	r.Total += len(locs)
	room := MaxMatches - len(r.Matches)
	if room <= 0 || len(locs) == 0 {
		return
	}
	// Character offsets are counted forward from the last match, so a long
	// field is read once however many of its matches are returned.
	var at, chars int
	for _, loc := range locs[:min(room, len(locs))] {
		chars += utf8.RuneCountInString(text[at:loc[0]])
		at = loc[0]
		r.Matches = append(r.Matches, Match{
			Path:    path,
			Offset:  chars,
			Text:    clip(text[loc[0]:loc[1]], ContextChars),
			Context: around(text, loc[0], loc[1]),
		})
	}
}

// find is the byte ranges of every match in text, in order, not overlapping.
func (f *Finder) find(text string) [][]int {
	if f.re != nil {
		return f.re.FindAllStringIndex(text, -1)
	}
	var locs [][]int
	for from := 0; ; {
		i := strings.Index(text[from:], f.literal)
		if i < 0 {
			return locs
		}
		start := from + i
		from = start + len(f.literal)
		locs = append(locs, []int{start, from})
	}
}

// around is the text of a field around the match at [start, end): the match,
// with characters on each side so the whole is at most ContextChars. A match
// longer than that is cut to it.
func around(text string, start, end int) string {
	n := utf8.RuneCountInString(text[start:end])
	if n >= ContextChars {
		return clip(text[start:end], ContextChars)
	}
	room := ContextChars - n
	before := back(text, start, room/2)
	after := forward(text, end, room-utf8.RuneCountInString(text[before:start]))
	return text[before:after]
}

// back is the byte index n characters before i, or 0.
func back(text string, i, n int) int {
	for ; n > 0 && i > 0; n-- {
		_, size := utf8.DecodeLastRuneInString(text[:i])
		i -= size
	}
	return i
}

// forward is the byte index n characters after i, or the end of text.
func forward(text string, i, n int) int {
	for ; n > 0 && i < len(text); n-- {
		_, size := utf8.DecodeRuneInString(text[i:])
		i += size
	}
	return i
}

// clip is s cut to at most n characters.
func clip(s string, n int) string {
	return s[:forward(s, 0, n)]
}

// identifier is a key written after a dot in a path; any other key is
// written in brackets as a JSON string.
var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func childPath(parent, key string) string {
	if identifier.MatchString(key) {
		return parent + "." + key
	}
	quoted, _ := json.Marshal(key) //nolint:errchkjson // a string always marshals
	return parent + "[" + string(quoted) + "]"
}
