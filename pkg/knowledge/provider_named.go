package knowledge

import (
	"slices"
	"strings"
)

// The sources of what people call by a name of its own (#3588). Their provider
// is internal/namesearch, which the portal's wiring installs with Add.
const (
	sourceProjects     = "projects"
	sourceSites        = "sites"
	sourceApplications = "applications"
	sourceCollections  = "collections"
)

// How well a thing matches, for the order among those of its kind.
const (
	scoreName   = 1.0
	scoreInName = 0.8
	scoreNamed  = 0.6
	scoreText   = 0.4
)

// NameScore is how well something called names, the first the one people know it
// by, matches the query's words, 0 when it does not (#3588): it is named so, its
// name starts with or holds them, the query holds its whole name, or its names
// and text together hold every word, a word by its first letters too.
func NameScore(q *Query, names []string, text string) float64 {
	m := matcherFor(q, rankingLexical)
	best := stepMeaning
	for _, name := range names {
		best = min(best, m.nameStep(name))
	}
	switch best {
	case stepIsName:
		return scoreName
	case stepInName:
		return scoreInName
	}
	if len(names) > 0 && m.asksFor(names[0]) {
		return scoreNamed
	}
	held := wordsOf(strings.Join(names, "\n") + "\n" + text)
	if len(m.words) > 0 && m.held(held, startOrWord) == len(m.words) {
		return scoreText
	}
	return 0
}

// asksFor reports whether the query holds every word of name.
func (m matcher) asksFor(name string) bool {
	own := wordsOf(name)
	return len(own) > 0 && !slices.ContainsFunc(own, func(w string) bool { return !slices.Contains(m.all, w) })
}

// admitter is a provider that answers only some callers. One it does not admit
// is neither asked for them nor named as a source that did not answer.
type admitter interface{ Admits(caller Caller) bool }

func admits(p Provider, caller Caller) bool {
	a, ok := p.(admitter)
	return !ok || a.Admits(caller)
}
