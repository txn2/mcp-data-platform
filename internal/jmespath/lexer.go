// Package jmespath compiles and runs JMESPath expressions
// (https://jmespath.org/specification.html) over decoded JSON, within limits.
//
// An expression is a caller's, and the data is whatever an upstream answered,
// so neither is trusted: an expression is compiled under a length and a
// nesting limit, and run under a limit on the work it does and on the values
// it builds. A run past a limit is an error, as a run on data of the wrong
// type is. No error repeats a value from the data.
package jmespath

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxLength is the longest expression compiled, in bytes.
const MaxLength = 4096

type kind int

const (
	tEOF kind = iota
	tName
	tQuoted
	tNumber
	tLiteral
	tDot
	tStar
	tFlatten
	tFilter
	tLBracket
	tRBracket
	tLBrace
	tRBrace
	tLParen
	tRParen
	tComma
	tColon
	tCurrent
	tExpref
	tPipe
	tOr
	tAnd
	tNot
	tEQ
	tNE
	tLT
	tLTE
	tGT
	tGTE
)

// token is one token: text is a name, value a literal or a number (an int).
type token struct {
	kind  kind
	text  string
	value any
	at    int
}

// SyntaxError is an expression that does not compile: what is wrong, and the
// byte it is at.
type SyntaxError struct {
	Expression string
	At         int
	Message    string
}

// Error implements error.
func (e *SyntaxError) Error() string {
	return fmt.Sprintf("%s at character %d of %s", e.Message, e.At+1, quoted(e.Expression))
}

// quoted is an expression as an error repeats it: its start, when it is long.
func quoted(expr string) string {
	const most = 200
	if len(expr) <= most {
		return strconv.Quote(expr)
	}
	return strconv.Quote(strings.ToValidUTF8(expr[:most], "")) + "..."
}

// symbols are the tokens spelled with fixed characters, the longest first
// where one starts another.
var symbols = []struct {
	text string
	kind kind
}{
	{"[?", tFilter},
	{"[]", tFlatten},
	{"||", tOr},
	{"&&", tAnd},
	{"==", tEQ},
	{"!=", tNE},
	{"<=", tLTE},
	{">=", tGTE},
	{"[", tLBracket},
	{"]", tRBracket},
	{"{", tLBrace},
	{"}", tRBrace},
	{"(", tLParen},
	{")", tRParen},
	{".", tDot},
	{"*", tStar},
	{",", tComma},
	{":", tColon},
	{"@", tCurrent},
	{"&", tExpref},
	{"|", tPipe},
	{"!", tNot},
	{"<", tLT},
	{">", tGT},
}

type lexer struct {
	src string
	at  int
}

func (l *lexer) fail(at int, format string, args ...any) error {
	return &SyntaxError{Expression: l.src, At: at, Message: fmt.Sprintf(format, args...)}
}

// tokens reads the whole expression.
func (l *lexer) tokens() ([]token, error) {
	var out []token
	for {
		t, err := l.next()
		if err != nil {
			return nil, err
		}
		out = append(out, t)
		if t.kind == tEOF {
			return out, nil
		}
	}
}

func (l *lexer) next() (token, error) {
	l.at += len(l.src[l.at:]) - len(strings.TrimLeft(l.src[l.at:], " \t\r\n"))
	if l.at == len(l.src) {
		return token{kind: tEOF, at: l.at}, nil
	}
	switch c := l.src[l.at]; c {
	case '"':
		return l.quotedName()
	case '\'':
		return l.rawString()
	case '`':
		return l.literal()
	default:
		if isNameStart(c) {
			return l.name(), nil
		}
		if c == '-' || isDigit(c) {
			return l.number()
		}
		return l.symbol()
	}
}

// symbol reads a token spelled with fixed characters.
func (l *lexer) symbol() (token, error) {
	for _, s := range symbols {
		if strings.HasPrefix(l.src[l.at:], s.text) {
			t := token{kind: s.kind, text: s.text, at: l.at}
			l.at += len(s.text)
			return t, nil
		}
	}
	if l.src[l.at] == '=' {
		return token{}, l.fail(l.at, "a comparison is written ==, not =")
	}
	r, _ := utf8.DecodeRuneInString(l.src[l.at:])
	return token{}, l.fail(l.at, "unexpected character %q", r)
}

func isNameStart(c byte) bool {
	return c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func (l *lexer) name() token {
	start := l.at
	for l.at < len(l.src) && (isNameStart(l.src[l.at]) || isDigit(l.src[l.at])) {
		l.at++
	}
	return token{kind: tName, text: l.src[start:l.at], at: start}
}

func (l *lexer) number() (token, error) {
	start := l.at
	l.at++
	for l.at < len(l.src) && isDigit(l.src[l.at]) {
		l.at++
	}
	n, err := strconv.Atoi(l.src[start:l.at])
	if err != nil {
		return token{}, l.fail(start, "%q is not a whole number", l.src[start:l.at])
	}
	return token{kind: tNumber, text: l.src[start:l.at], value: n, at: start}, nil
}

// delimited reads to the closing delimiter, past any escaped one, and returns
// what is between them as written.
func (l *lexer) delimited(what string) (string, error) {
	start, end := l.at, l.src[l.at]
	for i := start + 1; i < len(l.src); i++ {
		switch l.src[i] {
		case '\\':
			i++
		case end:
			l.at = i + 1
			return l.src[start+1 : i], nil
		}
	}
	return "", l.fail(start, "%s that is not closed", what)
}

func (l *lexer) quotedName() (token, error) {
	start := l.at
	text, err := l.delimited("a quoted name")
	if err != nil {
		return token{}, err
	}
	var name string
	if err := json.Unmarshal([]byte(`"`+text+`"`), &name); err != nil {
		return token{}, l.fail(start, "a quoted name that is not a JSON string")
	}
	return token{kind: tQuoted, text: name, at: start}, nil
}

// rawString reads '...', in which \' is a quote, \\ a backslash, and any other
// backslash itself.
func (l *lexer) rawString() (token, error) {
	start := l.at
	text, err := l.delimited("a string")
	if err != nil {
		return token{}, err
	}
	return token{kind: tLiteral, value: strings.NewReplacer(`\'`, `'`, `\\`, `\`).Replace(text), at: start}, nil
}

// literal reads a JSON value between backticks.
func (l *lexer) literal() (token, error) {
	start := l.at
	text, err := l.delimited("a literal")
	if err != nil {
		return token{}, err
	}
	text = strings.ReplaceAll(text, "\\`", "`")
	v, err := Decode([]byte(text))
	if err != nil {
		return token{}, l.fail(start, "a literal that is not JSON (text is written '...')")
	}
	return token{kind: tLiteral, value: v, at: start}, nil
}
