package filelist

import (
	"testing"

	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// No value a person can choose is in the text of a statement: each is a
// parameter, whatever is in it.
func TestValuesAreParameters(t *testing.T) {
	const odd = `odd' OR ? $1 --`
	c := Caller{
		Claims: resource.Claims{Sub: odd + "id", Email: odd + "mail", Personas: []string{odd + "persona"}},
		Key:    odd + "key", Persona: odd + "persona", Outside: []string{odd + "guest"},
	}
	list, err := c.list(c.libraries(files)).Rows(listquery.Request{Query: odd, Page: 1, PerPage: 10}, fileID)
	require.NoError(t, err)
	place := Place{Path: odd + "path"}
	for name, q := range map[string]sq.SelectBuilder{
		"list": list.Column(c.isNew()), "scopes": c.scopes(), "shared": c.sharedCount(), "among": c.among([]string{odd}), "lost": c.lost(odd),
		"folders": c.foldersOf(c.libraries(files), c.libraries(folders), place, ""), "found": c.foldersOf(c.libraries(files), c.libraries(folders), place, odd),
	} {
		text, args, err := q.ToSql()
		require.NoError(t, err, name)
		assert.NotContains(t, text, "odd", name)
		assert.NotContains(t, text, "?", name)
		assert.NotEmpty(t, args, name)
	}
}
