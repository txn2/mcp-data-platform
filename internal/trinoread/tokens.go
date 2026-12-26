package trinoread

import (
	"strings"
	"unicode/utf8"
)

// kind is what a token is.
type kind int

const (
	blank       kind = iota // spaces and comments
	word                    // a keyword or a name without quotes
	quotedName              // "name" or `name`
	stringText              // 'text'
	placeholder             // :name
	sign                    // anything else, one character each
)

// token is a piece of the query and where it begins.
type token struct {
	kind kind
	text string
	at   int
}

// is reports a keyword, in any case.
func (t token) is(keyword string) bool { return t.kind == word && strings.EqualFold(t.text, keyword) }

// name is a name without its quotes, empty for what is no name.
func (t token) name() string {
	switch t.kind {
	case word:
		return t.text
	case quotedName:
		q := t.text[:1]
		return strings.ReplaceAll(t.text[1:len(t.text)-1], q+q, q)
	default:
		return ""
	}
}

// value is the content of a text.
func (t token) value() string { return strings.ReplaceAll(t.text[1:len(t.text)-1], "''", "'") }

func withoutBlanks(tokens []token) []token {
	out := make([]token, 0, len(tokens))
	for _, t := range tokens {
		if t.kind != blank {
			out = append(out, t)
		}
	}
	return out
}

// split cuts sql into tokens. Put together again they are sql.
func split(sql string) ([]token, error) {
	var out []token
	for i := 0; i < len(sql); {
		k, end := next(sql, i)
		if end < 0 {
			return nil, notRead(msgUnfinished)
		}
		out = append(out, token{kind: k, text: sql[i:end], at: i})
		i = end
	}
	return out, nil
}

// next is the kind of the token at i and where it ends, below zero when it
// never does.
func next(sql string, i int) (k kind, end int) {
	switch c := sql[i]; {
	case c == '\'':
		return stringText, quoteEnd(sql, i)
	case c == '"' || c == '`':
		return quotedName, quoteEnd(sql, i)
	case strings.HasPrefix(sql[i:], "--"):
		return blank, lineEnd(sql, i)
	case strings.HasPrefix(sql[i:], "/*"):
		return blank, commentEnd(sql, i)
	case strings.IndexByte(" \t\r\n", c) >= 0:
		return blank, i + 1
	case isWordByte(c):
		return word, wordEnd(sql, i)
	case c == ':':
		return afterColon(sql, i)
	default:
		return sign, i + 1
	}
}

// afterColon is a placeholder when a name follows the colon at i.
func afterColon(sql string, i int) (k kind, end int) {
	end = i + 1
	for end < len(sql) && isPlaceholderByte(sql[end]) {
		end++
	}
	if end == i+1 {
		return sign, end
	}
	return placeholder, end
}

// quoteEnd is the end of what begins with a quote at i. The quote doubled
// stands for itself.
func quoteEnd(sql string, i int) int {
	quote := sql[i]
	for j := i + 1; j < len(sql); j++ {
		if sql[j] != quote {
			continue
		}
		if j+1 < len(sql) && sql[j+1] == quote {
			j++
			continue
		}
		return j + 1
	}
	return -1
}

func lineEnd(sql string, i int) int {
	if n := strings.IndexAny(sql[i:], "\r\n"); n >= 0 {
		return i + n
	}
	return len(sql)
}

func commentEnd(sql string, i int) int {
	if n := strings.Index(sql[i+2:], "*/"); n >= 0 {
		return i + 2 + n + 2
	}
	return -1
}

func wordEnd(sql string, i int) int {
	for i < len(sql) && isWordByte(sql[i]) {
		i++
	}
	return i
}

// isWordByte takes every byte above ASCII as part of a word: Trino names have
// none without quotes, so such a word is no keyword.
func isWordByte(c byte) bool {
	return isPlaceholderByte(c) || c >= utf8.RuneSelf || c == '$' || c == '@'
}

func isPlaceholderByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}
