// Package liquidblank gives site templates Liquid's blank and empty as
// Shopify defines them (#3009): two values that compare as the keywords do,
// bound into every render, and the rewrite that puts a keyword on the left
// of a comparison in if, elsif and unless, since the engine asks the left
// operand to compare. Kept apart from siterender for its size budget.
//
// The same scan hands every other comparison to the renderer's own filters
// (compare.go, #3080), which compare a content record's marks as the
// characters they stand for.
package liquidblank

import (
	"maps"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/osteele/liquid/parser"
	"github.com/osteele/liquid/values"
)

// Liquid's blank and empty (#3009). The engine has neither keyword: both read
// as variables nobody set, which are nil, so {% if notice != blank %} held
// for an empty notice and drew an empty bar. Shopify Liquid defines them:
// blank matches nil, false, a string of nothing but whitespace, and an empty
// list or mapping; empty matches an empty string, list or mapping.
//
// Each is bound as a value whose own comparison says that. The engine asks
// the left side of == and != to compare, so a condition that names the
// keyword on the right is turned around as it is parsed: x != blank is read
// as blank != x. Nothing else about the condition changes, the file's line
// numbers included.

// The keywords' names, as a template writes them.
const (
	keywordBlank = "blank"
	keywordEmpty = "empty"
)

// keyword is blank or empty as a template value: equal to what it matches,
// and nothing when written out.
type keyword struct {
	matches func(any) bool
}

var keywords = map[string]keyword{ //nolint:gochecknoglobals // the two fixed keywords
	keywordBlank: {matches: isBlank},
	keywordEmpty: {matches: isEmpty},
}

// Interface is nil: a keyword has no value of its own.
func (keyword) Interface() any { return nil }

// Int is 0: a keyword is not a number.
func (keyword) Int() int { return 0 }

// Equal reports whether other is what the keyword matches.
func (k keyword) Equal(other values.Value) bool { return k.matches(other.Interface()) }

// Less is false: a keyword orders before and after nothing.
func (keyword) Less(values.Value) bool { return false }

// Contains is false: a keyword holds nothing.
func (keyword) Contains(values.Value) bool { return false }

// IndexValue is nil: a keyword has no items.
func (keyword) IndexValue(values.Value) values.Value { return values.ValueOf(nil) }

// PropertyValue is nil: a keyword has no properties.
func (keyword) PropertyValue(values.Value) values.Value { return values.ValueOf(nil) }

// Test is false: a keyword alone is not a condition that holds.
func (keyword) Test() bool { return false }

// isBlank is Shopify's blank: nil, false, a string of nothing but whitespace,
// and an empty list or mapping.
func isBlank(v any) bool {
	rv, ok := liquidValue(v)
	if !ok {
		return true
	}
	switch rv.Kind() {
	case reflect.Bool:
		return !rv.Bool()
	case reflect.String:
		return strings.TrimSpace(rv.String()) == ""
	}
	return hasNothing(rv)
}

// isEmpty is Shopify's empty: an empty string, list or mapping.
func isEmpty(v any) bool {
	rv, ok := liquidValue(v)
	if !ok {
		return false
	}
	if rv.Kind() == reflect.String {
		return rv.Len() == 0
	}
	return hasNothing(rv)
}

// liquidValue is v as the engine compares it, false for nil.
func liquidValue(v any) (reflect.Value, bool) {
	v = values.ToLiquid(v)
	if v == nil {
		return reflect.Value{}, false
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return reflect.Value{}, false
		}
		rv = rv.Elem()
	}
	return rv, true
}

// hasNothing reports an empty list or mapping.
func hasNothing(rv reflect.Value) bool {
	switch rv.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len() == 0
	}
	return false
}

// WithKeywords is vars with blank and empty bound, for a render.
func WithKeywords(vars map[string]any) map[string]any {
	out := make(map[string]any, len(vars))
	maps.Copy(out, vars)
	for name, k := range keywords {
		if _, set := out[name]; !set {
			out[name] = k
		}
	}
	return out
}

// conditionTags are the tags whose arguments are one condition.
var conditionTags = map[string]bool{"if": true, "elsif": true, "unless": true} //nolint:gochecknoglobals // a fixed set

// KeywordsFirst is source with every condition that compares something to
// blank or empty turned around to name the keyword first. Text inside raw and
// comment, which Liquid does not run, is left as written.
func KeywordsFirst(source string) string {
	if !strings.Contains(source, keywordBlank) && !strings.Contains(source, keywordEmpty) {
		return source
	}
	var out strings.Builder
	quiet := ""
	for _, tok := range parser.Scan(source, parser.SourceLoc{}, nil) {
		text := tok.Source
		if tok.Type == parser.TagTokenType {
			text, quiet = turnToken(tok, quiet)
		}
		_, _ = out.WriteString(text)
	}
	return out.String()
}

// turnToken is one tag's source with its condition turned, and the end tag
// the scan is waiting for inside raw or comment ("" outside them).
func turnToken(tok parser.Token, quiet string) (text, waitFor string) {
	switch {
	case quiet != "":
		if tok.Name == quiet {
			quiet = ""
		}
	case tok.Name == "raw" || tok.Name == "comment":
		quiet = "end" + tok.Name
	case conditionTags[tok.Name] && tok.Args != "":
		return turnTag(tok.Source, tok.Args), quiet
	}
	return tok.Source, quiet
}

// turnTag is a tag's source with its condition turned around.
func turnTag(source, args string) string {
	turned := turnCondition(args)
	if turned == args {
		return source
	}
	at := strings.LastIndex(source, args)
	return source[:at] + turned + source[at+len(args):]
}

// maxTurns bounds the comparisons turned in one condition.
const maxTurns = 64

// turnCondition is a condition with each comparison to a keyword on its right
// turned to name the keyword first; one it cannot read is left as written,
// for the engine to report.
func turnCondition(cond string) string {
	for range maxTurns {
		toks, ok := lexCondition(cond)
		if !ok {
			return cond
		}
		next, turned := turnOne(cond, toks)
		if !turned {
			return cond
		}
		cond = next
	}
	return cond
}

// turnOne turns the first comparison of something to a keyword around.
func turnOne(cond string, toks []condToken) (string, bool) {
	for i := 1; i+1 < len(toks); i++ {
		if toks[i].kind != tokCompare || !toks[i+1].isKeyword() || !endsOperand(toks, i+2) {
			continue
		}
		start := operandStart(toks, i)
		if start == i || (start == i-1 && toks[start].isKeyword()) || inFilter(toks, start) {
			continue
		}
		left := cond[toks[start].from:toks[i-1].to]
		replaced := cond[toks[start].from:toks[i+1].to]
		turned := cond[toks[i+1].from:toks[i+1].to] + " " + cond[toks[i].from:toks[i].to] + " " + left
		// The condition keeps its lines, so the engine's line numbers do.
		turned += strings.Repeat("\n", max(strings.Count(replaced, "\n")-strings.Count(turned, "\n"), 0))
		return cond[:toks[start].from] + turned + cond[toks[i+1].to:], true
	}
	return cond, false
}

// endsOperand reports whether the token at i ends the operand before it: the
// condition's end, and, or, or a closing parenthesis.
func endsOperand(toks []condToken, i int) bool {
	return i == len(toks) || toks[i].kind == tokJoin || toks[i].text == ")"
}

// inFilter reports an operand that is a filter's name or argument, which a
// comparison cannot take apart: the condition is left for the engine to read
// as written.
func inFilter(toks []condToken, start int) bool {
	if start == 0 {
		return false
	}
	switch toks[start-1].text {
	case "|", ":", ",":
		return true
	}
	return false
}

// operandStart is the first token of the operand ending just before the
// comparison at op. An operand is a value with its properties and indexes,
// or a parenthesized group: it ends at the nearest join, comparison, comma,
// filter bar or unmatched opening bracket.
func operandStart(toks []condToken, op int) int {
	depth := 0
	for k := op - 1; k >= 0; k-- {
		switch t := toks[k]; {
		case t.text == ")" || t.text == "]":
			depth++
		case t.text == "(" || t.text == "[":
			if depth == 0 {
				return k + 1
			}
			depth--
		case depth == 0 && t.kind != tokOperand:
			return k + 1
		}
	}
	return 0
}

// The kinds of a condition's tokens.
const (
	tokOperand = iota // a value, a property or a bracket
	tokCompare        // == or !=
	tokJoin           // and, or
	tokOther          // every other operator or mark
)

// condToken is one token of a condition and where it lies.
type condToken struct {
	kind     int
	text     string
	from, to int
}

func (t condToken) isKeyword() bool {
	_, ok := keywords[t.text]
	return t.kind == tokOperand && ok
}

// lexCondition reads a condition as the engine's lexer does, false for one
// holding a character it would not read.
func lexCondition(s string) ([]condToken, bool) {
	var toks []condToken
	for i := 0; i < len(s); {
		if strings.ContainsRune(" \t\r\n", rune(s[i])) {
			i++
			continue
		}
		end, kind := lexOne(s, i)
		if end <= i {
			return nil, false
		}
		toks = append(toks, condToken{kind: kind, text: s[i:end], from: i, to: end})
		i = end
	}
	return toks, true
}

// lexOne is the end and kind of the token starting at i; an end at i is a
// character the lexer does not read.
func lexOne(s string, i int) (end, kind int) {
	c := s[i]
	switch {
	case c == '"' || c == '\'':
		return min(SkipQuoted(s, i)+1, len(s)), tokOperand
	case isWordStart(c):
		return lexWord(s, i)
	case isDigit(c) || (c == '-' && isDigit(at(s, i+1))):
		return numberEnd(s, i+1), tokOperand
	case strings.HasPrefix(s[i:], ".."):
		return i + 2, tokOther
	case strings.IndexByte(".[]()", c) >= 0:
		return i + 1, tokOperand
	}
	return lexMark(s, i)
}

// at is the byte at i, 0 past the end.
func at(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

// lexWord reads a name: and and or join, contains compares, and anything else
// is a value.
func lexWord(s string, i int) (end, kind int) {
	end = wordEnd(s, i)
	switch s[i:end] {
	case "and", "or":
		return end, tokJoin
	case "contains":
		return end, tokOther
	}
	return end, tokOperand
}

// lexMark reads an operator or a mark.
func lexMark(s string, i int) (end, kind int) {
	for _, op := range []string{"==", "!="} {
		if strings.HasPrefix(s[i:], op) {
			return i + len(op), tokCompare
		}
	}
	for _, op := range []string{">=", "<=", "<", ">", ",", "|", ":"} {
		if strings.HasPrefix(s[i:], op) {
			return i + len(op), tokOther
		}
	}
	return i, tokOther
}

func isWordStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= utf8.RuneSelf
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// wordEnd is the end of a name: letters, digits, _ and -, and a closing ?.
func wordEnd(s string, i int) int {
	for i < len(s) && (isWordStart(s[i]) || isDigit(s[i]) || s[i] == '-') {
		i++
	}
	if i < len(s) && s[i] == '?' {
		i++
	}
	return i
}

// numberEnd is the end of a number's digits and decimal point.
func numberEnd(s string, i int) int {
	for i < len(s) && (isDigit(s[i]) || (s[i] == '.' && i+1 < len(s) && isDigit(s[i+1]))) {
		i++
	}
	return i
}

// SkipQuoted is the index of the quote closing the string opening at i, reading
// strings as the engine's lexer does: backslash escapes in double quotes only.
func SkipQuoted(s string, i int) int {
	quote := s[i]
	for i++; i < len(s) && s[i] != quote; i++ {
		if quote == '"' && s[i] == '\\' {
			i++
		}
	}
	return i
}
