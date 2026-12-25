// Package trinoread decides whether Trino SQL that an administrator stored
// for the platform to run later is one statement that only reads (#3466), and
// fills the :name values into it.
//
// The text is split into the tokens of Trino's grammar, so that a word in a
// string, a quoted name or a comment is never taken for part of the statement.
// The first token of a statement settles its kind: in Trino's grammar only a
// query begins with SELECT, WITH, VALUES, TABLE or a parenthesis, and a query
// holds no statement that changes data. The one way out of that grammar is a
// table function that hands a text to the database behind a catalog. Such a
// text is held to the same rule.
package trinoread

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// NotReadError says why a text is not one statement that only reads. Its text
// is for the person who wrote the query.
type NotReadError struct{ Msg string }

func (e *NotReadError) Error() string { return e.Msg }

func notRead(msg string) error { return &NotReadError{Msg: msg} }

// The refusals.
const (
	msgEmpty      = "the query is empty"
	msgOnlyRead   = "only one query that reads can be used here, such as SELECT"
	msgUnfinished = "the query has a quote or a comment that never ends"
	msgHandedOn   = "a query handed on to another database has to stand in the query as one text, and may only read"
)

// reads are the words a statement that only reads begins with. EXPLAIN is
// judged apart: with ANALYZE it runs what it explains.
var reads = []string{"select", "with", "values", "table", "show", "describe", "desc"}

const wordExplain = "explain"

// opening begins a query in parentheses, options and arguments.
const opening = "("

// Check reports why sql is not one statement that only reads, nil when it is.
// Values that are filled in later stand in it as :name.
func Check(sql string) error {
	_, err := Statement(sql)
	return err
}

// Statement is sql without the semicolon at its end, which Trino does not
// take, when it is one statement that only reads.
func Statement(sql string) (string, error) {
	tokens, err := split(sql)
	if err != nil {
		return "", err
	}
	code := withoutBlanks(tokens)
	end := len(sql)
	for len(code) > 0 && code[len(code)-1].text == ";" {
		end = code[len(code)-1].at
		code = code[:len(code)-1]
	}
	if len(code) == 0 {
		return "", notRead(msgEmpty)
	}
	if !readsOnly(code) || severalStatements(code) {
		return "", notRead(msgOnlyRead)
	}
	if err := checkPassThrough(code); err != nil {
		return "", err
	}
	return sql[:end], nil
}

// readsOnly judges a statement by the token it begins with.
func readsOnly(code []token) bool {
	i := 0
	for i < len(code) && code[i].text == opening {
		i++
	}
	if i == len(code) {
		return false
	}
	if code[i].is(wordExplain) {
		return i == 0 && explainsOnly(code[1:])
	}
	return code[i].kind == word && slices.Contains(reads, strings.ToLower(code[i].text))
}

// explainsOnly reports whether what follows EXPLAIN is only planned, not run.
func explainsOnly(code []token) bool {
	if len(code) > 0 && code[0].text == opening {
		end := slices.IndexFunc(code, func(t token) bool { return t.text == ")" })
		if end < 0 {
			return false
		}
		code = code[end+1:]
	}
	if len(code) == 0 || code[0].is("analyze") {
		return false
	}
	return !code[0].is(wordExplain) || explainsOnly(code[1:])
}

// severalStatements reports a semicolon between statements. One inside a
// routine that the query defines for itself (WITH FUNCTION) ends a line of
// that routine.
func severalStatements(code []token) bool {
	if len(code) > 1 && code[0].is("with") && code[1].is("function") {
		return false
	}
	return slices.ContainsFunc(code, func(t token) bool { return t.text == ";" })
}

// passThroughNames are the table functions that hand a text to the database
// behind a catalog, by the last part of their name.
var passThroughNames = []string{"query", "raw_query"}

// passThroughArgument is the argument of each that holds the text.
const passThroughArgument = "query"

// checkPassThrough holds the text of each such function to the rule.
func checkPassThrough(code []token) error {
	for i, t := range code {
		if !slices.Contains(passThroughNames, strings.ToLower(t.name())) || i == 0 || code[i-1].text != "." || i+1 == len(code) || code[i+1].text != opening {
			continue
		}
		text, found, err := argumentText(code[i+2:], passThroughArgument)
		if err != nil {
			return err
		}
		if found && !foreignReads(text) {
			return notRead(msgHandedOn)
		}
	}
	return nil
}

// argumentText is the value of a function's argument by name, or of its first
// one when it is given without a name. found is false for a function that is
// called without it.
func argumentText(code []token, name string) (text string, found bool, err error) {
	for n, arg := range arguments(code) {
		value, named := byName(arg, name)
		if !named && n > 0 || named && value == nil {
			continue
		}
		arg = value
		if len(arg) != 1 || arg[0].kind != stringText {
			return "", false, notRead(msgHandedOn)
		}
		return arg[0].value(), true, nil
	}
	return "", false, nil
}

// namedFrom is where the value of an argument begins that has a name: after
// the name, "=" and ">".
const namedFrom = 3

// byName is what name => gives an argument: nothing for one with another
// name, and the argument itself for one given without a name.
func byName(arg []token, name string) (value []token, named bool) {
	if len(arg) < namedFrom || arg[1].text != "=" || arg[2].text != ">" {
		return arg, false
	}
	if !strings.EqualFold(arg[0].name(), name) {
		return nil, true
	}
	return arg[namedFrom:], true
}

// arguments splits what follows an opening parenthesis at its commas.
func arguments(code []token) [][]token {
	var out [][]token
	var arg []token
	depth := 0
	for _, t := range code {
		switch t.text {
		case opening, "[":
			depth++
		case ")", "]":
			depth--
		}
		if depth < 0 {
			break
		}
		if depth == 0 && t.text == "," {
			out, arg = append(out, arg), nil
			continue
		}
		arg = append(arg, t)
	}
	if len(arg) > 0 {
		out = append(out, arg)
	}
	return out
}

// foreignChanges are the words that make a query of another database change
// something: some of them allow a change inside a query.
var foreignChanges = []string{
	"insert", "update", "delete", "merge", "into", "truncate", "drop", "create", "alter", "grant",
	"revoke", "call", "exec", "execute", "copy", "replace", "set", "do", "lock", "refresh", "vacuum",
}

// foreignReads judges a text for another database. Its dialect is not known,
// so it is held to more: one statement that begins as a query and holds no
// word, outside its strings and names, that changes something, and nothing
// that another dialect may read differently. A text that is
// not SQL, such as the JSON of a search engine, begins with a brace.
func foreignReads(text string) bool {
	tokens, err := split(text)
	if err != nil {
		return false
	}
	code := withoutBlanks(tokens)
	if len(code) > 0 && (code[0].text == "{" || code[0].text == "[") {
		return true
	}
	if len(code) == 0 || severalStatements(code) || code[0].is(wordExplain) || !readsOnly(code) {
		return false
	}
	return !slices.ContainsFunc(tokens, changesOrUnclear)
}

// changesOrUnclear reports a word that changes something, and a spelling that
// some databases split into tokens differently than Trino does.
func changesOrUnclear(t token) bool {
	switch t.kind {
	case word:
		return strings.HasPrefix(t.text, "$") || slices.Contains(foreignChanges, strings.ToLower(t.text))
	case stringText, quotedName:
		return strings.Contains(t.text, `\'`) || strings.Contains(t.text, `\"`)
	case blank:
		return strings.HasPrefix(t.text, "/*!")
	default:
		return t.text == "#"
	}
}

// Names are the :name values of a query, each once, in the order they appear.
func Names(sql string) ([]string, error) {
	tokens, err := split(sql)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range tokens {
		if t.kind == placeholder && !slices.Contains(out, t.text[1:]) {
			out = append(out, t.text[1:])
		}
	}
	return out, nil
}

// Fill puts a literal in the place of each :name. A :name inside a string, a
// quoted name or a comment is text and stays.
func Fill(sql string, literals map[string]string) (string, error) {
	tokens, err := split(sql)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, t := range tokens {
		if t.kind != placeholder {
			_, _ = out.WriteString(t.text)
			continue
		}
		literal, ok := literals[t.text[1:]]
		if !ok {
			return "", fmt.Errorf("unresolved placeholder %q", t.text)
		}
		_, _ = out.WriteString(literal)
	}
	return out.String(), nil
}

// IsNotRead reports whether err is a refusal of this package.
func IsNotRead(err error) bool {
	var refused *NotReadError
	return errors.As(err, &refused)
}
