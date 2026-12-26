//go:build integration

package trashapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/trashapi"
)

func TestWhatTrashRefuses_RealDB(t *testing.T) {
	w := deleted(t)
	type problem struct{ Detail string }
	for _, ask := range []string{"GET /list", "POST /empty", "GET /asset/a1/content", "GET /collection/c1/assets"} {
		method, at, _ := strings.Cut(ask, " ")
		var p problem
		assert.Equal(t, http.StatusUnauthorized, w.ask("", method, at, "", &p), ask)
	}
	for query, code := range map[string]int{"everyone=true": 403, "f.colour=red": 400, "f.left=9d": 400, "sort=shoe": 400} {
		var p problem
		assert.Equal(t, code, w.ask("ann", http.MethodGet, "/list?"+query, "", &p), query)
		assert.NotEmpty(t, p.Detail, query)
	}
	for _, id := range []string{"asset:", "page:p1", ":a1"} {
		var p problem
		assert.Equal(t, http.StatusBadRequest, w.ask("ann", http.MethodPost, "/bulk", `{"action":"purge","ids":["`+id+`"]}`, &p), id)
		assert.Contains(t, p.Detail, "each id is a kind and an id", id)
	}
	_, ids := w.list("ann", "")
	assert.Len(t, ids, 4, "nothing was removed")

	// An administrator may restore the collection, and so sees all it holds.
	var in trashapi.Inside
	require.Equal(t, http.StatusOK, w.ask("root", http.MethodGet, "/collection/c1/assets", "", &in))
	assert.Zero(t, in.Hidden)
	assert.Len(t, in.Items, 2)
	_, ids = w.list("ann", "f.deleted_by=ANN@example.com&sort=-left")
	assert.Equal(t, []string{annsFile, "w1", "c1"}, ids, "an address is one however it is written")
}

func TestTrashThatCannotBeRead_RealDB(t *testing.T) {
	w := deleted(t)
	require.NoError(t, w.db.Close())
	for at, want := range map[string]int{"/list": 500, "/asset/a1/content": 404, "/resource/" + annsFile + "/content": 404, "/collection/c1/assets": 404} {
		var p struct{ Detail string }
		assert.Equal(t, want, w.ask("ann", http.MethodGet, at, "", &p), at)
		assert.NotContains(t, p.Detail, "sql", at)
	}
	var p struct{ Detail string }
	assert.Equal(t, http.StatusInternalServerError, w.ask("ann", http.MethodPost, "/empty", "", &p))
	assert.Equal(t, "the list could not be read", p.Detail)
	assert.Contains(t, w.objects.held, "k/a1")
}
