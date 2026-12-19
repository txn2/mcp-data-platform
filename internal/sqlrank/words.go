package sqlrank

import (
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/opranking"
)

// headlineWeight is how many times more a match in a record's headline, what it
// says it is about, counts than one in the rest of its text (#2954, #3188).
// Every ranking reads the weight here.
const headlineWeight = 3

const (
	// maxWords is how many words of a query a ranking weighs apart.
	maxWords = 32
	// namedFloor is the part of a query a title must hold, its words weighed
	// by rarity, before holding only some of them counts. Below it the words of
	// a plain question meet titles by chance, and similarity ranks those better
	// alone: from here up, no question of the fixed set (test/acceptance,
	// issue_3188) finds its page lower than without the credit.
	namedFloor = 0.25
)

// Words scores a record by the words of a query it holds (#3188): 1 for a
// headline holding every word, a third for a text that does, and for a title
// holding only some of them the share of the query they are, each word weighed by
// how few headlines hold it. A record named for a rare word of the query so keeps
// the credit when the other words are missing, and one that holds every word
// scores above one that holds some in the same place.
//
// Its methods render the parts of a statement over the rows a search may return.
// Each names the record's columns by themselves, and a statement defines asked
// before it reads Part. The words are compared as a tsvector holds them, so no
// character of a caller's text is read as tsquery syntax.
type Words struct {
	// Param is the placeholder the query's text is bound at.
	Param string
	// FTS and Headline are the record's stored full-text columns: all of its
	// text, and what it says it is about, its title at weight A.
	FTS, Headline string
}

// Whole is the condition that a record's text holds every word.
func (w Words) Whole() string { return w.FTS + " @@ " + ftsquery.AllWords(w.Param) }

// InText is the score of a record whose text holds every word.
func (Words) InText() string { return fmt.Sprintf("1::float8 / %d", headlineWeight) }

// About is the condition that a record's headline holds any of the words: every
// record Part scores is one of them.
func (w Words) About() string { return w.Headline + " @@ " + ftsquery.AnyWord(w.Param) }

// Asked renders the common table expressions ending in asked, the query's words,
// each with how rare it is among the headlines of about: what follows FROM to
// read the records About holds of. A record that is not among them, because the
// caller may not read it, is not counted.
func (w Words) Asked(about string) string {
	// #nosec G201 -- the relation and column are the store's, and the query's
	// text is bound at Param.
	return fmt.Sprintf("held AS MATERIALIZED (SELECT unnest(tsvector_to_array(%s)) AS word FROM %s), "+
		"asked AS MATERIALIZED (SELECT lexeme, 1 / sqrt(1 + (SELECT COUNT(*) FROM held WHERE word = lexeme)) AS weight FROM (%s) w)",
		w.Headline, about, ftsquery.EachWord(w.Param, maxWords))
}

// Part is the score a record About holds of earns by its headline. It is NULL
// when the title holds no word, and counts only where Counts says.
func (w Words) Part() string {
	// #nosec G201 -- the column is the store's.
	return fmt.Sprintf("CASE WHEN %[1]s @@ %[2]s THEN 1 ELSE (SELECT "+
		"SUM(weight) FILTER (WHERE lexeme = ANY(tsvector_to_array(ts_filter(%[1]s, '{a}')))) / SUM(weight) FROM asked) END",
		w.Headline, ftsquery.AllWords(w.Param))
}

// Counts is the condition that score, one Part or InText gave, is enough of the
// query to count. InText always is.
func (Words) Counts(score string) string { return fmt.Sprintf("%s >= %g", score, namedFloor) }

// Blend is the hybrid score in [0,1] of a similarity mapped onto [0,1] and a
// score Words gave.
func Blend(similarity, lexical string) string {
	return fmt.Sprintf("%g * (%s) + %g * (%s)", opranking.SemanticWeight, similarity, 1-opranking.SemanticWeight, lexical)
}

// ByWords is the score of a knowledge page ranked by words alone: how often and how close
// together tsq's words are, divided by 1 + log(length) so a short dense match
// outranks a long single mention (#587) and mapped into (0,1), with the
// headline weighed headlineWeight times the text (#2954).
func ByWords(fts, headline, tsq string) string {
	return fmt.Sprintf("(ts_rank_cd(%[1]s, %[3]s, %[4]d) + %[5]d * ts_rank_cd('{0.1, 0.2, 1, 1}', %[2]s, %[3]s, %[4]d)) / %[6]d",
		fts, headline, tsq, lexRankNormalization, headlineWeight, headlineWeight+1)
}
