package datasetindex

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMatchedColumns(t *testing.T) {
	t.Parallel()
	const text = "id: The key.\namount: Net of refunds, in dollars.\ntax: Tax in dollars.\nfee: A fee in dollars.\ntip: A tip in dollars."
	for name, tc := range map[string]struct {
		query string
		want  []string
	}{
		"the best line leads, three at most": {"refunds in dollars", []string{"amount: Net of refunds, in dollars.", "tax: Tax in dollars.", "fee: A fee in dollars."}},
		"case and marks do not matter":       {"REFUNDS?", []string{"amount: Net of refunds, in dollars."}},
		"no line holds a word":               {"warehouse", []string{}},
		"only short words":                   {"in of", nil},
	} {
		assert.Equal(t, tc.want, matchedColumns(text, queryWords(tc.query)), name)
	}
	assert.Nil(t, matchedColumns("", []string{"amount"}))
}

// TestIndexedColumns: text over the limit is cut at a line, never inside one.
func TestIndexedColumns(t *testing.T) {
	assert.Equal(t, "a: one\nb: two", indexedColumns("a: one\nb: two"))
	line := "c: " + strings.Repeat("x", 97)
	exact := strings.Repeat("y", maxColumnText)
	assert.Equal(t, exact, indexedColumns(exact))
	assert.Equal(t, exact, indexedColumns(exact+"\n"+line), "a line that ends at the limit is kept")
	got := indexedColumns(strings.Repeat(line+"\n", 5000))
	assert.LessOrEqual(t, len(got), maxColumnText)
	assert.Greater(t, len(got), maxColumnText-len(line)-2)
	assert.True(t, strings.HasSuffix(got, line))
	assert.Empty(t, indexedColumns(strings.Repeat("z", maxColumnText+1)))
}
