package ftsquery

import "fmt"

// Waiting renders how a search with an embedding ranks a record whose own
// embedding is not written yet (#3616). Its similarity to the query is unknown.
// Taken as none, a record named for what was asked stood below every embedded
// one that holds the words somewhere in its text. So a name that holds every
// word counts as a close match until the embedding is there: the closer, the
// less it holds beside them.
type Waiting struct {
	// Param is the placeholder the query's text is bound at.
	Param string
	// Name is the SQL expression of the record's name.
	Name string
}

// A name holding every word has at least waitingNamed of the similarity scale
// [0,1], and all of it when it holds nothing else. Embedded records named for
// a query are in the same range (nomic-embed-text).
const waitingNamed = 0.85

// split is the name with the marks that join its words made spaces, as the
// stored full text holds it beside the name as written.
func (w Waiting) split() string {
	return "regexp_replace(" + w.Name + ", '[-_./:]+', ' ', 'g')"
}

// Named is the condition that the name holds every word of the query. It parses
// the name, so a statement asks it only of records that wait and whose stored
// text holds the words.
func (w Waiting) Named() string {
	return fmt.Sprintf("to_tsvector('english', %s || ' ' || %s) @@ %s", w.Name, w.split(), AllWords(w.Param))
}

// Similarity is the similarity in [0,1] a record Named holds of is ranked by.
func (w Waiting) Similarity() string {
	return fmt.Sprintf("%g + %g * LEAST(1, length(to_tsvector('english', %s::text))::float8 / GREATEST(1, length(to_tsvector('english', %s))))",
		waitingNamed, 1-waitingNamed, w.Param, w.split())
}

// Cosine is Similarity as the cosine in [-1,1] that maps onto it.
func (w Waiting) Cosine() string { return "2 * (" + w.Similarity() + ") - 1" }
