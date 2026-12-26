package assetlist

import (
	"regexp"
	"slices"
	"testing"

	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

var placeholder = regexp.MustCompile(`\$\d+`)

// No value a person can choose is in the text of a statement: each is a
// parameter, whatever is in it.
func TestValuesAreParameters(t *testing.T) {
	const odd = `odd' OR ? $1 --`
	c := Caller{Reach: portaldomain.NewReach(odd+"id", odd+"mail", odd+"persona", portaldomain.ScopeAll), Key: odd + "key"}
	assets := c.list(map[string][]string{filterConnection: {odd + "connection"}})
	collections := c.collectionList()
	for name, one := range map[string]struct {
		l       listquery.SQL
		columns []string
		filters map[string][]string
	}{
		"assets":      {assets, []string{rowColumns, c.facts()}, map[string][]string{filterScope: {"mine"}, filterAccess: {odd}, filterCollection: {odd}, filterSource: {odd}, filterUnopened: {"30d"}}},
		"collections": {collections, []string{collectionID, c.collectionFacts()}, map[string][]string{filterScope: {"shared"}, filterTag: {odd}, filterAssets: {noAssets}}},
	} {
		q, err := one.l.Rows(listquery.Request{Query: odd, Filters: one.filters, Page: 1, PerPage: 10}, one.columns...)
		require.NoError(t, err, name)
		text, args, err := q.ToSql()
		require.NoError(t, err, name)
		assert.NotContains(t, text, "odd", name)
		assert.NotContains(t, text, "?", name)
		used := placeholder.FindAllString(text, -1)
		assert.Len(t, slices.Compact(slices.Sorted(slices.Values(used))), len(args), name)
	}
}

// A condition that cannot be written as text is met by no row.
func TestTermsFailClosed(t *testing.T) {
	var terms terms
	assert.Equal(t, nothing, terms.text(sq.Expr("a = ? AND b = '?'", "x")))
	assert.Equal(t, nothing, terms.text(sq.Select()))
	assert.Empty(t, terms.values)
}
