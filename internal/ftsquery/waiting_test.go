package ftsquery

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Every use of the name and of the query is the expression and the placeholder
// it was given: a statement binds the text and never writes it. What the
// ranking does with them is TestWaiting_RealDB.
func TestWaiting_NamesOnlyWhatItWasGiven(t *testing.T) {
	w := Waiting{Param: "$2", Name: "r.name"}
	assert.Equal(t, `to_tsvector('english', r.name || ' ' || regexp_replace(r.name, '[-_./:]+', ' ', 'g')) @@ plainto_tsquery('english', $2)`, w.Named())
	assert.Contains(t, w.Similarity(), "to_tsvector('english', $2::text)")
	assert.Equal(t, "2 * ("+w.Similarity()+") - 1", w.Cosine())
}
