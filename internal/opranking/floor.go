package opranking

const (
	// oneWordFloor is the score a single word asks for. One word gives the
	// model no context, and it places a made-up one as near to some text as
	// ScoreFloor is.
	oneWordFloor = 0.46
	// questionFloor is the score a question, of questionWords or more, asks for.
	// The model places an answer in other words farther from a question than two
	// texts that name the same thing.
	questionFloor = 0.425
	questionWords = 3
)

// Floor is the blended score (SemanticWeight times the similarity mapped onto
// [0,1]) an item that does not hold the query's words must reach to be a result
// of it (#3717). Every source that finds items by meaning leaves out those
// below it, so a count is of items that match and not of the nearest ones
// however far away.
//
// The values were measured on nomic-embed-text, as ScoreFloor was: they leave
// nothing for a made-up word in a few hundred pages, and lose no answer to a
// question asked in other words than the answer's.
func Floor(query string) float64 {
	switch words := len(Tokens(query)); {
	case words <= 1:
		return oneWordFloor
	case words >= questionWords:
		return questionFloor
	}
	return ScoreFloor
}

// Near reports whether an item found by meaning alone, with this blended score,
// is a result of query.
func Near(query string, score float64) bool { return score >= Floor(query) }

// NearCosine is Near for a source that has the cosine itself.
func NearCosine(query string, cosine float64) bool {
	return Near(query, SemanticWeight*(cosine+1)/2)
}
