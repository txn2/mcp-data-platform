package listquery

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPlaceOf(t *testing.T) {
	ids := []string{"c", "b", "a"}
	assert.Equal(t, Place{Next: "b", Position: 1, Total: 3}, PlaceOf(ids, "c"))
	assert.Equal(t, Place{Previous: "c", Next: "a", Position: 2, Total: 3}, PlaceOf(ids, "b"))
	assert.Equal(t, Place{Previous: "b", Position: 3, Total: 3}, PlaceOf(ids, "a"))
	assert.Equal(t, Place{Total: 3}, PlaceOf(ids, "gone"))
	assert.Equal(t, Place{}, PlaceOf(nil, "a"))
}

func TestMemoryPlaceIsInTheWholeList(t *testing.T) {
	list := Memory[string]{Text: func(s string) []string { return []string{s} }, Default: strings.Compare}
	id := func(s string) string { return s }
	items := []string{"beta", "alpha", "gamma", "other"}
	req := Request{Query: "a", Page: 2, PerPage: 1}
	assert.Equal(t, Place{Previous: "beta", Position: 3, Total: 3}, list.Place(items, req, id, "gamma"), "whatever page is shown")
	assert.Equal(t, Place{Total: 3}, list.Place(items, req, id, "other"), "the search leaves it out")
	assert.Equal(t, Place{}, list.Place(nil, Request{}, id, "x"))
}
