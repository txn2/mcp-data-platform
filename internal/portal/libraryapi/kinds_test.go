package libraryapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
)

// section is the rule of a person who has Prompts and nothing else, and opens
// one prompt.
type section struct{ err error }

func (section) Reaches(_ context.Context, kind library.Kind) bool {
	return kind == library.KindPrompt || kind == library.KindFile
}

func (s section) Open(_ context.Context, _ library.Kind, ids []string) (map[string]library.Item, error) {
	out := map[string]library.Item{}
	for _, id := range ids {
		if id == "open" {
			out[id] = library.Item{Name: "Weekly sales"}
		}
	}
	return out, s.err
}

func (section) Describe(context.Context, []library.Item) error { return nil }

func serve(lib *fakeLibrary, by library.Opener) *http.ServeMux {
	mux := http.NewServeMux()
	Mount(Config{Library: lib, Opener: func(*http.Request) library.Opener { return by }})(mux, access.New(access.Config{Shares: fakeShares{}}))
	return mux
}

// The other sections' items are opened and starred by their own rule, and an
// item that does not open answers as one that is not there (#3654).
func TestItemsOfOtherSections(t *testing.T) {
	lib := &fakeLibrary{}
	mux, who := serve(lib, section{}), &access.User{UserID: "u1", Email: "ann@example.com"}
	star := func(path string) int {
		return call(mux, who, http.MethodPut, "/api/v1/portal/favorites/"+path, "").Code
	}
	assert.Equal(t, http.StatusNoContent, star("prompt/open"))
	assert.Equal(t, http.StatusNotFound, star("prompt/closed"))
	assert.Equal(t, http.StatusNotFound, star("project/open"), "a section the person does not have")
	assert.Equal(t, http.StatusBadRequest, star("file/open"), "a file is not a favorite")
	assert.Equal(t, http.StatusBadRequest, call(mux, who, http.MethodDelete, "/api/v1/portal/favorites/file/open", "").Code)
	assert.Equal(t, http.StatusNoContent, call(mux, who, http.MethodPost, "/api/v1/portal/recents", `{"kind":"file","id":"open"}`).Code)
	assert.Equal(t, []string{"prompt:open"}, lib.starred)
	assert.Equal(t, []string{"file:open"}, lib.opened)

	assert.Equal(t, http.StatusNotFound, call(serve(lib, section{err: errBoom}), who, http.MethodPut, "/api/v1/portal/favorites/prompt/open", "").Code)
	none := http.NewServeMux()
	Mount(Config{Library: lib})(none, access.New(access.Config{Shares: fakeShares{}}))
	assert.Equal(t, http.StatusNotFound, call(none, who, http.MethodPut, "/api/v1/portal/favorites/prompt/open", "").Code, "without the sections")
	assert.Equal(t, http.StatusOK, call(none, who, http.MethodGet, "/api/v1/portal/recents", "").Code)
}

func TestTheListsAreAskedForKindsAndAnOrder(t *testing.T) {
	lib := &fakeLibrary{items: []library.Item{}}
	mux, who := serve(lib, section{}), &access.User{UserID: "u1", Email: "ann@example.com"}
	get := func(path string) int { return call(mux, who, http.MethodGet, "/api/v1/portal/"+path, "").Code }
	assert.Equal(t, http.StatusOK, get("recents?kind=project&kind=file&limit=8"))
	assert.Equal(t, library.Query{Kinds: []library.Kind{library.KindProject, library.KindFile}, Limit: 8}, lib.query)
	assert.Equal(t, http.StatusOK, get("favorites?sort=name"))
	assert.Equal(t, library.Query{Sort: library.ByName}, lib.query)
	for _, bad := range []string{"recents?kind=", "favorites?kind=asset&kind=folder", "favorites?sort=at"} {
		assert.Equal(t, http.StatusBadRequest, get(bad), bad)
	}
}

func TestWhichItemsOfAKindAreStarred(t *testing.T) {
	lib := &fakeLibrary{}
	mux, who := serve(lib, section{}), &access.User{UserID: "u1", Email: "ann@example.com"}
	const path = "/api/v1/portal/favorites/ids"
	got := call(mux, who, http.MethodGet, path+"?kind=site", "")
	assert.Equal(t, http.StatusOK, got.Code)
	assert.JSONEq(t, `{"ids":["a site"]}`, got.Body.String())
	for _, bad := range []string{"", "?kind=file", "?kind=folder"} {
		assert.Equal(t, http.StatusBadRequest, call(mux, who, http.MethodGet, path+bad, "").Code, bad)
	}
	assert.Equal(t, http.StatusUnauthorized, call(mux, nil, http.MethodGet, path+"?kind=site", "").Code)
	lib.err = errBoom
	assert.Equal(t, http.StatusInternalServerError, call(mux, who, http.MethodGet, path+"?kind=site", "").Code)
}
