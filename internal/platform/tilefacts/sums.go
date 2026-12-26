package tilefacts

import (
	"regexp"
	"slices"
	"strings"
)

// sums are the columns of a statement whose values may be added up over its
// rows: the ones that are themselves a sum or a count of rows, or the
// difference of two such. An average, a share, a price or a count of distinct
// things added up is a wrong number, so a column it cannot tell about is not
// among them (#3540).
//
// It reads the outermost SELECT only. A statement whose rows overlap or lose
// duplicates (UNION, ROLLUP, DISTINCT) has no such columns.
func sums(sql string, columns []string) []string {
	items := selectItems(lex(sql))
	if len(items) != len(columns) {
		return nil
	}
	var out []string
	for i, column := range columns {
		p := parser{tokens: items[i]}
		if p.sum() && p.aliasOnly() && !slices.Contains(out, column) {
			out = append(out, column)
		}
	}
	return out
}

// token matches a comment, a quoted text or name, a number, a word or one sign.
var token = regexp.MustCompile(`(?s)--[^\n]*|/\*.*?\*/|'(?:[^']|'')*'|"(?:[^"]|"")*"|\d+(?:\.\d+)?|[A-Za-z_][A-Za-z0-9_]*|\S`)

// lex is a statement as its tokens, words in lower case, without comments.
func lex(sql string) []string {
	var out []string
	for _, t := range token.FindAllString(sql, -1) {
		if !strings.HasPrefix(t, "--") && !strings.HasPrefix(t, "/*") {
			out = append(out, strings.ToLower(t))
		}
	}
	return out
}

// breaking are the words that make rows overlap or drop duplicates.
var breaking = []string{"union", "intersect", "except", "rollup", "cube", "grouping"}

// selectItems are the expressions of the outermost SELECT, each as its tokens.
func selectItems(tokens []string) [][]string {
	from, to := outermost(tokens)
	if from < 0 || from >= to || tokens[from] == "distinct" {
		return nil
	}
	return split(tokens[from:to])
}

// outermost is where the expressions of the outermost SELECT begin and end,
// from -1 when there is none or its rows are not to be added up.
func outermost(tokens []string) (from, to int) {
	depth := 0
	from, to = -1, len(tokens)
	for i, t := range tokens {
		depth += nesting(t)
		switch {
		case depth > 0:
		case slices.Contains(breaking, t):
			return -1, to
		case t == "select" && from < 0:
			from = i + 1
		case t == "from" && from >= 0 && to == len(tokens):
			to = i
		}
	}
	return from, to
}

// The signs around what belongs together.
const (
	opening = "("
	closing = ")"
)

// nesting is how much deeper the text is after t.
func nesting(t string) int {
	switch t {
	case opening:
		return 1
	case closing:
		return -1
	}
	return 0
}

// split cuts tokens at the commas outside parentheses.
func split(tokens []string) [][]string {
	var out [][]string
	depth, start := 0, 0
	for i, t := range tokens {
		switch t {
		case opening:
			depth++
		case closing:
			depth--
		case ",":
			if depth == 0 {
				out = append(out, tokens[start:i])
				start = i + 1
			}
		}
	}
	return append(out, tokens[start:])
}

// parser reads one expression from its start.
type parser struct {
	tokens []string
	at     int
}

func (p *parser) next() string {
	if p.at < len(p.tokens) {
		return p.tokens[p.at]
	}
	return ""
}

func (p *parser) take(t string) bool {
	if p.next() != t {
		return false
	}
	p.at++
	return true
}

// sum reads terms joined by + and -.
func (p *parser) sum() bool {
	if !p.term() {
		return false
	}
	for p.take("+") || p.take("-") {
		if !p.term() {
			return false
		}
	}
	return true
}

// term reads one sum, scaled by a number or not.
func (p *parser) term() bool {
	if !p.factor() {
		return false
	}
	for p.next() == "*" || p.next() == "/" {
		p.at++
		if !number(p.next()) {
			return false
		}
		p.at++
	}
	return true
}

// factor reads a sum or a count, or one inside parentheses or a function that
// keeps it one.
func (p *parser) factor() bool {
	switch {
	case p.take(opening):
		return p.sum() && p.take(closing)
	case p.take("coalesce"), p.take("round"):
		return p.rounded()
	case p.take("cast"):
		return p.take(opening) && p.sum() && p.take("as") && p.skipTo()
	case p.take("sum"), p.take("count"), p.take("count_if"):
		return p.added()
	}
	return false
}

// rounded reads a sum, and to how many digits when that is said.
func (p *parser) rounded() bool {
	return p.take(opening) && p.sum() && (p.next() != "," || p.numbers()) && p.take(closing)
}

// added reads what a sum or a count is of, which is each row once.
func (p *parser) added() bool {
	if !p.take(opening) || p.next() == "distinct" || !p.skipTo() {
		return false
	}
	if p.take("filter") && (!p.take(opening) || !p.skipTo()) {
		return false
	}
	return p.next() != "over"
}

// numbers reads ", 2".
func (p *parser) numbers() bool {
	if !p.take(",") || !number(p.next()) {
		return false
	}
	p.at++
	return true
}

// skipTo reads past the parenthesis that closes the one already read.
func (p *parser) skipTo() bool {
	for depth := 1; p.at < len(p.tokens); p.at++ {
		switch p.tokens[p.at] {
		case opening:
			depth++
		case closing:
			depth--
			if depth == 0 {
				p.at++
				return true
			}
		}
	}
	return false
}

// aliasOnly reports that nothing but the column's name is left.
func (p *parser) aliasOnly() bool {
	p.take("as")
	return len(p.tokens)-p.at <= 1
}

func number(t string) bool { return t != "" && t[0] >= '0' && t[0] <= '9' }
