// Package ftsquery is the one place the platform's full-text searches build
// the tsquery they match a caller's words with (#2838).
//
// A search that ranks with an embedding as well (hybrid) matches every word:
// the vector arm already returns the rows that are near the intent whatever
// their words, so the lexical arm adds the rows that hold the whole phrase. A
// search that ranks by words alone (no embedder, or the embedder did not
// answer in time) matches any word and ranks by how many match and how well:
// an agent's intent is a sentence, and a sentence whose every word is in one
// row matches almost nothing, so requiring all of them answered "outbound
// orders count" with no rows at all.
//
// A ranking that weighs the words apart (#3188) reads them one at a time with
// EachWord.
package ftsquery

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// AllWords is the tsquery matching rows that hold every word of the text bound
// at param (a placeholder such as "$2" or "?"): plainto_tsquery, whose
// lexemes are joined with &.
func AllWords(param string) string {
	return "plainto_tsquery('english', " + param + ")"
}

// AllWordsAsWritten is AllWords for values that are codes, names and addresses
// rather than sentences: no word is stemmed or left out, so "ACME-2041" and
// "The Post" match as they stand. It matches a to_tsvector('simple', ...).
func AllWordsAsWritten(param string) string {
	return "plainto_tsquery('simple', " + param + ")"
}

// AnyWord is the tsquery matching rows that hold at least one word of the text
// bound at param. It is plainto_tsquery's query with every & made |: the same
// lexemes, stemmed and stop words removed, by the same configuration. The
// default parser never puts a space inside a lexeme, so " & " occurs in the
// query's text only between lexemes (a URL's & is inside its quoted lexeme),
// and the text form of a tsquery is valid tsquery input. Text of stop words
// alone gives an empty query, which matches nothing, as plainto_tsquery's
// does.
func AnyWord(param string) string {
	return "replace(" + AllWords(param) + "::text, ' & ', ' | ')::tsquery"
}

// For is the tsquery a search matches with: AllWords when it also ranks with
// an embedding, AnyWord when it ranks by words alone.
func For(param string, hybrid bool) string {
	if hybrid {
		return AllWords(param)
	}
	return AnyWord(param)
}

// EachWord renders a SELECT of the words of the text bound at param, as a
// tsvector holds them, in the order they were written and at most limit of
// them.
func EachWord(param string, limit int) string {
	return "SELECT lexeme FROM unnest(to_tsvector('english', " + param + "::text)) ORDER BY positions[1], lexeme LIMIT " + strconv.Itoa(limit)
}

// MinPrefix is how many letters a word a person types must have before it also
// matches the words that start with it (#3251): one letter would match nearly
// every row.
const MinPrefix = 2

// maxPrefixWords is how many words of a typed search Prefixes reads.
const maxPrefixWords = 32

// Prefixes is the tsquery text, for to_tsquery, that a search typed in the
// portal matches with (#3251): every word, as a whole word or the start of one
// (word:*), joined with &. The words are read in Go as runs of letters and
// digits, so no character of the caller's text reaches tsquery syntax: quotes,
// :, *, & and | separate words and are never operators. A word shorter than
// MinPrefix matches only as a whole word. Text with no word gives "".
func Prefixes(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) > maxPrefixWords {
		words = words[:maxPrefixWords]
	}
	for i, w := range words {
		if utf8.RuneCountInString(w) >= MinPrefix {
			words[i] = w + ":*"
		}
	}
	return strings.Join(words, " & ")
}

// PrefixQuery is the tsquery of Prefixes' text bound at param. Each word
// matches as the english configuration stems it, so "quarterly:*" matches the
// lexeme "quarter" a stored "Quarterly" became, or as it was typed: stemming
// changes the letters of a word still being typed ("phy" becomes "phi"), which
// then starts none of the words it is the start of (#3582). A word english
// leaves out ("the") is left out, since no stored text holds it.
func PrefixQuery(param string) string {
	return "(SELECT string_agg('(' || to_tsquery('english', w)::text || ' | ' || to_tsquery('simple', w)::text || ')', ' & ')::tsquery" +
		" FROM unnest(string_to_array(" + param + "::text, ' & ')) AS w WHERE numnode(to_tsquery('english', w)) > 0)"
}
