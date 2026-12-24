package datasetindex

import (
	"slices"
	"strings"
	"unicode"
)

const (
	// maxHitColumns is how many of a dataset's columns one hit shows.
	maxHitColumns = 3
	// minWordLetters leaves out of a query the words too short to pick a
	// column by, such as "of" and "in".
	minWordLetters = 3
	// maxColumnText is how much of a dataset's column text is indexed.
	// PostgreSQL refuses an index entry over 1 MB, and the catalog is written
	// in one transaction, so one very wide table would stop the whole index.
	maxColumnText = 128 << 10
)

// indexedColumns is the column text as it is indexed: whole lines, up to the
// limit.
func indexedColumns(text string) string {
	if len(text) <= maxColumnText {
		return text
	}
	return text[:max(strings.LastIndexByte(text[:maxColumnText+1], '\n'), 0)]
}

// queryWords are the words of a query a column is picked by, in lower case.
func queryWords(query string) []string {
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return slices.DeleteFunc(words, func(w string) bool { return len(w) < minWordLetters })
}

// matchedColumns are the lines of a dataset's column text that hold the most
// of the query's words, so a hit shows the column it was found by.
func matchedColumns(text string, words []string) []string {
	if text == "" || len(words) == 0 {
		return nil
	}
	type scored struct {
		line  string
		words int
	}
	var found []scored
	for line := range strings.SplitSeq(text, "\n") {
		lower, n := strings.ToLower(line), 0
		for _, w := range words {
			if strings.Contains(lower, w) {
				n++
			}
		}
		if n > 0 {
			found = append(found, scored{line, n})
		}
	}
	slices.SortStableFunc(found, func(a, b scored) int { return b.words - a.words })
	out := make([]string, 0, maxHitColumns)
	for _, f := range found[:min(len(found), maxHitColumns)] {
		out = append(out, f.line)
	}
	return out
}
