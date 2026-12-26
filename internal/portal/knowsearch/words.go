package knowsearch

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
)

// The database puts these around a word that matches.
const (
	wordStart = "\x02"
	wordEnd   = "\x03"
)

// mostMarked is how much of a result's text is looked through: the page shows
// its first lines.
const mostMarked = 2000

// selectWords reads what a search is in, as the search itself compares words:
// "returns" is in "Returned". $1 are the texts, $2 the words of the search and
// $3 how a match is set apart.
func selectWords() string {
	return `
SELECT t.n, ts_headline('english', t.v, q.q, $3), q.words
  FROM (SELECT ` + ftsquery.PrefixQuery("$2") + ` AS q,
               ARRAY(SELECT rtrim(w, ':*') FROM unnest(string_to_array($2, ' & ')) w WHERE numnode(to_tsquery('english', w)) > 0) AS words) q,
       unnest($1::text[]) WITH ORDINALITY AS t(v, n)
 WHERE q.q IS NOT NULL`
}

// markWords fills in the words to mark in each result.
func (d *Details) markWords(ctx context.Context, items []Result, text string) error {
	typed := ftsquery.Prefixes(text)
	if d.DB == nil || typed == "" || len(items) == 0 {
		return nil
	}
	texts := make([]string, len(items))
	for i := range items {
		one := items[i].Name + "\n" + items[i].Text
		texts[i] = strings.ToValidUTF8(one[:min(len(one), mostMarked)], "")
	}
	rows, err := d.DB.QueryContext(ctx, selectWords(), pq.Array(texts), typed,
		"HighlightAll=true, StartSel="+wordStart+", StopSel="+wordEnd)
	if err != nil {
		return fmt.Errorf("reading the words that were found: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n int
		var marked string
		var words []string
		if err := rows.Scan(&n, &marked, pq.Array(&words)); err != nil {
			return fmt.Errorf("reading the words that were found: %w", err)
		}
		items[n-1].Words = wordsIn(texts[n-1], marked, words)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading the words that were found: %w", err)
	}
	return nil
}

// wordsIn are the words set apart in marked, each once, and those of typed that
// are inside a longer name, such as "orders" in "sales.orders".
func wordsIn(text, marked string, typed []string) []string {
	out := []string{}
	add := func(w string) {
		if w != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, w) }) {
			out = append(out, w)
		}
	}
	for part := range strings.SplitSeq(marked, wordStart) {
		if word, _, ok := strings.Cut(part, wordEnd); ok {
			add(word)
		}
	}
	text = strings.ToLower(text)
	for _, w := range typed {
		if len(w) >= ftsquery.MinPrefix && strings.Contains(text, w) {
			add(w)
		}
	}
	return out
}
