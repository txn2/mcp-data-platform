package knowledge

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/txn2/mcp-data-platform/internal/opranking"
)

// How a hit matched, as Hit.Match says it, best first (#3589). A provider sets
// MatchText or MatchMeaning when its store knows which, and leaves the rest to
// the Router.
const (
	// MatchName is a hit whose name is the query, starts with it or holds all
	// its words.
	MatchName = "name"
	// MatchNamePart is a hit whose name holds most of the words.
	MatchNamePart = "name_part"
	// MatchText is a hit whose text, tags or description hold the words.
	MatchText = "text"
	// MatchMeaning is a hit close to the query in meaning, whatever words it
	// holds.
	MatchMeaning = "meaning"
)

// step is how well a hit matched, 0 the best. It decides before anything else
// where the hit stands among those of every source.
type step int

const (
	// stepLinked is a hit no words were compared for: it is linked to an entity
	// the query names, or the query has no words.
	stepLinked step = iota
	stepIsName
	stepInName
	stepNamePart
	stepText
	stepMeaning
)

// match is the step as Hit.Match says it, "" for one without words.
func (s step) match() string {
	return [...]string{"", MatchName, MatchName, MatchNamePart, MatchText, MatchMeaning}[s]
}

// kindOrder is what decides between hits that match equally well: the kinds of
// one line are of one rank, and lines and kinds are best first. A source that is
// not listed ranks with the third line, after the ones named there.
var kindOrder = [...][]string{
	{sourceProjects, sourceSites, sourceApplications, sourceCollections},
	{SourceKnowledgePages, SourceAssets, SourceScripts, SourcePrompts, SourceResources, SourceAttributes},
	{SourceWork, SourceCatalog, SourceGovernance, SourceConnections, SourceEndpoints, SourceTools, SourceInsights},
	{SourceMemory, SourceFeedback, SourceCalls, SourceSessions},
}

const unlistedLine = 2

// kindPlace is where a source stands in kindOrder.
func kindPlace(source string) (line, place int) {
	for i, kinds := range kindOrder {
		if at := slices.Index(kinds, source); at >= 0 {
			return i, at
		}
	}
	return unlistedLine, len(kindOrder[unlistedLine])
}

// ranked is a hit with what decides its place.
type ranked struct {
	Hit
	source      string
	step        step
	line, place int
}

// compareRanked is the one order of a search's hits: how they match, then what
// they are, then how well each matched within its source.
func compareRanked(a, b ranked) int {
	return cmp.Or(
		cmp.Compare(a.step, b.step),
		cmp.Compare(a.line, b.line),
		cmp.Compare(b.Score, a.Score),
		cmp.Compare(a.place, b.place),
		cmp.Compare(a.source, b.source),
		cmp.Compare(a.Ref, b.Ref),
	)
}

// matcher says how hits match one query.
type matcher struct {
	// all is every word of the query, words those that say something.
	all, words []string
	// meaning is true when the sources ranked by meaning too, so a hit may have
	// been found without its words.
	meaning bool
}

// matcherFor is the matcher of a query ranked as ranking says.
func matcherFor(q *Query, ranking string) matcher {
	m := matcher{all: wordsOf(cmp.Or(strings.TrimSpace(q.Asked), q.Intent)), meaning: ranking == rankingHybrid}
	for _, w := range m.all {
		if !stopWords[w] {
			m.words = append(m.words, w)
		}
	}
	if len(m.words) == 0 {
		m.words = m.all
	}
	return m
}

// rank is a hit of source with its step, and with Match saying it.
func (m matcher) rank(source string, h Hit) ranked {
	r := ranked{Hit: h, source: source, step: m.stepOf(&h)}
	r.Match = r.step.match()
	r.line, r.place = kindPlace(source)
	return r
}

func (m matcher) stepOf(h *Hit) step {
	if h.linked || len(m.words) == 0 {
		return stepLinked
	}
	best := m.textStep(h)
	for _, name := range h.Names {
		best = min(best, m.nameStep(name))
	}
	return best
}

func (m matcher) textStep(h *Hit) step {
	switch {
	case h.Match == MatchMeaning:
		return stepMeaning
	case h.Match == MatchText, !m.meaning, m.held(wordsOf(h.Text), startOrWord) == len(m.words):
		return stepText
	}
	return stepMeaning
}

func (m matcher) nameStep(name string) step {
	words := wordsOf(name)
	if slices.Equal(words, m.all) {
		return stepIsName
	}
	if m.held(words, startOrWord) == len(m.words) {
		return stepInName
	}
	// More than half: the names a question shares a word with by chance are
	// ranked by their text and meaning, or every page about some data would come
	// before the one that explains structured data.
	if held := m.held(words, sameWord); held > len(m.words)-held {
		return stepNamePart
	}
	return stepMeaning
}

// held is how many of the query's words are among words, as same compares them.
func (m matcher) held(words []string, same func(word, asked string) bool) int {
	n := 0
	for _, asked := range m.words {
		if slices.ContainsFunc(words, func(w string) bool { return same(w, asked) }) {
			n++
		}
	}
	return n
}

func sameWord(word, asked string) bool { return word == asked || singular(word) == singular(asked) }

// startOrWord also finds a word by its first letters, as somebody types it: only
// where all of a query must be found, or "store" would name what is stored. A
// number is no start of a longer one.
func startOrWord(word, asked string) bool {
	return sameWord(word, asked) || !isNumber(asked) && strings.HasPrefix(word, asked)
}

func isNumber(w string) bool {
	return !strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsNumber(r) })
}

// singular is w without the ending of a plural.
func singular(w string) string {
	const shortest = 4 // "gas" and "bus" are no plurals
	if len(w) < shortest || strings.HasSuffix(w, "ss") {
		return w
	}
	if stem, ok := strings.CutSuffix(w, "ies"); ok {
		return stem + "y"
	}
	return strings.TrimSuffix(w, "s")
}

// wordsOf is the words of text as they are compared: in lower case, without
// accents, and apart at everything that is no letter or number.
func wordsOf(text string) []string {
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) || r == '\'' || r == '’' {
			return -1
		}
		return r
	}, norm.NFKD.String(strings.ToLower(text)))
	return strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// stopWords are the words of a query that say nothing about what is looked for,
// the ones PostgreSQL's English full-text search leaves out.
var stopWords = func() map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(`i me my myself we our ours ourselves you your yours yourself yourselves he him his
		himself she her hers herself it its itself they them their theirs themselves what which who whom this that these
		those am is are was were be been being have has had having do does did doing a an the and but if or because as
		until while of at by for with about against between into through during before after above below to from up down
		in out on off over under again further then once here there when where why how all any both each few more most
		other some such no nor not only own same so than too very s t can will just don dont should now`) {
		out[w] = true
	}
	return out
}()

// tooFar reports whether something found by its meaning alone is not near enough
// to the query to be a result of it (#3717). What holds the words always is.
func tooFar(q Query, meaningOnly bool, score float64) bool {
	return meaningOnly && !opranking.Near(q.Intent, score)
}

// matchedBy is what a store that says whether a record's words were found makes
// of Hit.Match.
func matchedBy(meaningOnly bool) string {
	if meaningOnly {
		return MatchMeaning
	}
	return MatchText
}
