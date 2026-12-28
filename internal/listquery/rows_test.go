package listquery

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadOnly(t *testing.T) {
	for query, want := range map[string]bool{"": false, "only=rows": true} {
		got, err := ReadOnly(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x?"+query, http.NoBody))
		require.NoError(t, err)
		assert.Equal(t, want, got, query)
	}
	_, err := ReadOnly(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x?only=everything", http.NoBody))
	var refused *RefusedError
	require.ErrorAs(t, err, &refused)
}

func TestCutSaysWhetherOthersFollow(t *testing.T) {
	req := Request{Page: 2, PerPage: 2}.PastPage()
	items, out := Cut([]string{"c", "d", "e"}, req)
	assert.Equal(t, []string{"c", "d"}, items)
	assert.Equal(t, 5, out.Total)
	assert.True(t, out.Capped)
	assert.NotNil(t, out.Filters)

	items, out = Cut([]string{"c", "d"}, req)
	assert.Equal(t, []string{"c", "d"}, items)
	assert.Equal(t, 4, out.Total)
	assert.False(t, out.Capped)

	q, err := SQL{From: "t", Reach: build().Select("1")}.Rows(req, "id")
	require.NoError(t, err)
	text, _, err := q.ToSql()
	require.NoError(t, err)
	assert.Contains(t, text, "LIMIT 3 OFFSET 2")
}
